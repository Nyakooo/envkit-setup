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
	current     string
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
		event := taskEvent{index: task.index, status: "完成", done: true, current: task.state.next}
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
			if task.item.npmPackage != "" {
				finish(task, installNPM(ctx, task, home, emit))
				return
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
			emit("等待安装", "")
			packages <- preparedPackage{task, file}
		})
	}

	go func() {
		preparation.Wait()
		close(packages)
	}()
	for pkg := range packages {
		task := pkg.task
		emit := func(status, line string) {
			send(taskEvent{index: task.index, status: status, log: line})
		}
		emit("安装中", "")
		cmd := exec.CommandContext(ctx, "sudo", "-n", "apt-get", "-o", "DPkg::Lock::Timeout=120", "install", "-y", "--no-install-recommends", pkg.file)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		err := stream(cmd, emit, "安装中")
		if err == nil {
			output, queryErr := exec.CommandContext(ctx, "dpkg-query", "-W", "-f=${db:Status-Status}\t${Version}", task.item.pkg).Output()
			status, version, _ := strings.Cut(strings.TrimSpace(string(output)), "\t")
			if queryErr != nil || status != "installed" || exec.CommandContext(ctx, "dpkg", "--compare-versions", version, "ge", task.state.next).Run() != nil {
				err = fmt.Errorf("安装后版本核对失败（目标 %s，实际 %s）", task.state.next, version)
			} else {
				task.state.next = version
			}
		}
		finish(task, err)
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
		err = downloadPackage(ctx, task.state.asset, payload, func(done, total int64) {
			if total > 0 {
				emit(fmt.Sprintf("下载 %d%%", min(100, done*100/total)), "")
			}
		}, task.item.pkg == "wechat")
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
				} else if (task.state.current != "" && !compare(ctx, task.state.current, fields["Version"])) ||
					((task.item.pkg == "chatgpt" || task.item.pkg == "wechat" || task.item.pkg == "dbx" || task.item.pkg == "sysbar") && task.state.next != fields["Version"]) {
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
	last    string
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
			w.last = line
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
	if err != nil && writer.last != "" {
		return fmt.Errorf("%w · %s", err, writer.last)
	}
	return err
}
