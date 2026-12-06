package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/unix"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "envkit:", err)
		os.Exit(1)
	}
}

func run() error {
	args := os.Args[1:]
	if len(args) == 1 {
		if args[0] == "--version" {
			fmt.Println(version)
			return nil
		}
		if args[0] == "--help" || args[0] == "-h" {
			fmt.Println("envkit          软件管理与 Ubuntu 初始化\nenvkit update   更新 EnvKit\nenvkit --version")
			return nil
		}
	}
	if len(args) > 1 || (len(args) == 1 && args[0] != "update") {
		return fmt.Errorf("未知命令，请运行 envkit --help")
	}
	if runtime.GOOS != "linux" || archName == "" {
		return fmt.Errorf("当前平台不受支持")
	}
	if os.Geteuid() == 0 {
		return fmt.Errorf("请使用普通用户运行")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if len(args) == 1 {
		return selfUpdate(ctx)
	}
	if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err != nil {
		return fmt.Errorf("需要交互式终端")
	}
	info, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return err
	}
	system := map[string]string{}
	for _, line := range strings.Split(string(info), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			system[key] = strings.Trim(value, `"'`)
		}
	}
	if system["ID"] != "ubuntu" || (system["VERSION_ID"] != "24.04" && system["VERSION_ID"] != "26.04") {
		return fmt.Errorf("支持 Ubuntu 24.04 和 26.04")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	m := newModel(ctx, home, system["VERSION_ID"])
	p := tea.NewProgram(m, tea.WithContext(ctx), tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err = p.Run()
	return err
}

func selfUpdate(ctx context.Context) error {
	fmt.Println("检查 EnvKit 最新正式 Release")
	next, bundle, err := latest(context.WithValue(ctx, forceReleaseRefresh{}, true), "Nyakooo/envkit-setup", "envkit-linux-"+runtime.GOARCH, nil)
	if err != nil {
		return err
	}
	if version != "dev" && !compare(ctx, version, next) {
		fmt.Println("已是最新版本", version)
		return nil
	}
	target, err := os.Executable()
	if err != nil {
		return err
	}
	target, err = filepath.EvalSymlinks(target)
	if err != nil {
		return err
	}
	temp, err := os.MkdirTemp("", "envkit-update-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	payload := filepath.Join(temp, "envkit")
	_, terminalErr := unix.IoctlGetTermios(int(os.Stdout.Fd()), unix.TCGETS)
	interactive := terminalErr == nil
	err = download(ctx, bundle, payload, func(done, total int64) {
		if !interactive {
			return
		}
		if total > 0 {
			fraction := min(20, int(done*20/total))
			fmt.Printf("\r下载 v%s [%s%s] %3d%%", next, strings.Repeat("█", fraction), strings.Repeat("░", 20-fraction), min(100, done*100/total))
		} else {
			fmt.Printf("\r下载 v%s · %.1f MiB", next, float64(done)/(1<<20))
		}
	})
	if interactive {
		fmt.Println()
	}
	if err != nil {
		return err
	}
	fmt.Println("SHA-256 校验通过，准备替换")
	staged, err := stageBinary(payload, "", target)
	if err != nil {
		return err
	}
	defer os.Remove(staged)
	verify, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(verify, staged, "--version").Output()
	if err != nil || strings.TrimSpace(string(output)) != next {
		return fmt.Errorf("发布包版本校验失败")
	}
	if err := os.Rename(staged, target); err != nil {
		return err
	}
	fmt.Println("EnvKit 已更新至", next)
	return nil
}
