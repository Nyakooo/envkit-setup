package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

type taskEvent struct {
	index       int
	status, log string
	done        bool
}
type taskPlan struct {
	index int
	item  entry
	state result
}

func executeTasks(ctx context.Context, plan []taskPlan, home string, events chan taskEvent) {
	defer close(events)
	downloads := make(chan struct{}, 4)
	type preparedPackage struct {
		task taskPlan
		file string
	}
	packages := make(chan preparedPackage, len(plan))
	var workers, preparation sync.WaitGroup
	send := func(event taskEvent) {
		select {
		case events <- event:
		case <-ctx.Done():
		}
	}
	finish := func(task taskPlan, err error) {
		event := taskEvent{index: task.index, status: "完成", done: true}
		if err != nil {
			event.status = "失败"
			event.log = err.Error()
		}
		send(event)
	}
	dir, dirErr := os.MkdirTemp("", "envkit-apt-*")
	if dirErr == nil {
		defer os.RemoveAll(dir)
	}
	for _, task := range plan {
		if task.item.pkg != "" {
			preparation.Add(1)
		}
		workers.Go(func() {
			emit := func(status, log string) {
				send(taskEvent{index: task.index, status: status, log: log})
			}
			if task.item.pkg == "" {
				finish(task, updateBinary(ctx, task, home, downloads, emit))
				return
			}

			defer preparation.Done()
			if dirErr != nil {
				finish(task, dirErr)
				return
			}
			file, err := preparePackage(ctx, task, dir, downloads, emit)
			if err != nil {
				finish(task, err)
				return
			}
			packages <- preparedPackage{task, file}
			emit("安装包就绪", "")
		})
	}

	preparation.Wait()
	close(packages)
	var ready []preparedPackage
	args := []string{"-n", "apt-get", "-o", "DPkg::Lock::Timeout=120", "install", "-y", "--no-install-recommends"}
	for pkg := range packages {
		ready = append(ready, pkg)
		args = append(args, pkg.file)
	}
	if len(ready) > 0 {
		command := exec.CommandContext(ctx, "sudo", args...)
		command.Env = append(os.Environ(), "LC_ALL=C")
		lastStatus := ""
		emit := func(status, log string) {
			if status != lastStatus {
				for _, pkg := range ready {
					send(taskEvent{index: pkg.task.index, status: status})
				}
				lastStatus = status
			}
			if log != "" {
				send(taskEvent{index: ready[0].task.index, status: status, log: log})
			}
		}
		emit("安装中", "")
		err := stream(command, emit, "安装中")
		for _, pkg := range ready {
			finish(pkg.task, err)
		}
	}
	workers.Wait()
}

func take(ctx context.Context, slots chan struct{}) error {
	select {
	case slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func updateBinary(ctx context.Context, task taskPlan, home string, downloads chan struct{}, emit func(string, string)) error {
	if err := take(ctx, downloads); err != nil {
		return err
	}
	defer func() { <-downloads }()
	emit("下载中", "")
	return releaseInstall(ctx, task.item, task.state, home, func(done, total int64) {
		if total > 0 {
			emit(fmt.Sprintf("下载 %d%%", min(100, done*100/total)), "")
		} else {
			emit(fmt.Sprintf("下载 %.1f MiB", float64(done)/(1<<20)), "")
		}
	})
}

func preparePackage(ctx context.Context, task taskPlan, parent string, downloads chan struct{}, emit func(string, string)) (string, error) {
	if err := take(ctx, downloads); err != nil {
		return "", err
	}
	defer func() { <-downloads }()
	dir, err := os.MkdirTemp(parent, task.item.pkg+"-")
	if err != nil {
		return "", err
	}
	emit("下载中", "")
	if task.state.asset.URL != "" {
		payload := filepath.Join(dir, "release.deb")
		err = download(ctx, task.state.asset, payload, func(done, total int64) {
			if total > 0 {
				emit(fmt.Sprintf("下载 %d%%", min(100, done*100/total)), "")
			}
		})
		if err == nil {
			var out []byte
			out, err = exec.CommandContext(ctx, "dpkg-deb", "-f", payload, "Package", "Version", "Architecture").Output()
			if err == nil {
				fields := map[string]string{}
				for _, line := range strings.Split(string(out), "\n") {
					if key, value, ok := strings.Cut(line, ": "); ok {
						fields[key] = value
					}
				}
				if fields["Package"] != task.item.pkg || (fields["Architecture"] != runtime.GOARCH && fields["Architecture"] != "all") {
					err = fmt.Errorf("发布包的软件包名称或架构不匹配")
				} else if !compare(ctx, task.state.current, fields["Version"]) ||
					(task.item.pkg == "chatgpt" && task.state.next != fields["Version"]) {
					err = fmt.Errorf("发布包版本不匹配")
				}
			}
		}
	} else {
		pkg := task.item.pkg + "=" + task.state.next
		command := exec.CommandContext(ctx, "apt-get", "download", pkg)
		command.Dir = dir
		err = stream(command, emit, "下载中")
	}
	if err != nil {
		return "", err
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.deb"))
	if err != nil || len(files) != 1 {
		return "", fmt.Errorf("未找到已下载的 APT 安装包")
	}
	return files[0], nil
}

type logWriter struct {
	pending string
	emit    func(string, string)
	status  string
}

func (w *logWriter) Write(bytes []byte) (int, error) {
	w.pending += string(bytes)
	for {
		index := strings.IndexAny(w.pending, "\r\n")
		if index < 0 {
			break
		}
		line := strings.TrimSpace(w.pending[:index])
		w.pending = w.pending[index+1:]
		if line != "" {
			status := w.status
			if strings.Contains(line, "Waiting for cache lock") {
				status = "等待 APT 锁"
			}
			w.emit(status, line)
		}
	}
	return len(bytes), nil
}

func stream(command *exec.Cmd, emit func(string, string), status string) error {
	writer := &logWriter{emit: emit, status: status}
	command.Stdout, command.Stderr = writer, writer
	err := command.Run()
	if writer.pending != "" {
		io.WriteString(writer, "\n")
	}
	return err
}
