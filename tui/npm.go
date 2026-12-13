package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var npmVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)

func npmCommand(ctx context.Context, home string, args ...string) *exec.Cmd {
	dir := os.Getenv("NVM_DIR")
	if dir == "" {
		if config := os.Getenv("XDG_CONFIG_HOME"); config != "" {
			dir = filepath.Join(config, "nvm")
		} else {
			dir = filepath.Join(home, ".nvm")
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "nvm.sh")); err == nil {
		nvmArgs := []string{"-c", `
			. "$NVM_DIR/nvm.sh" --no-use && nvm use --silent default
			exec npm "$@"
		`, "npm"}
		cmd := exec.CommandContext(ctx, "bash", append(nvmArgs, args...)...)
		cmd.Env = append(os.Environ(), "NVM_DIR="+dir)
		return cmd
	}
	return exec.CommandContext(ctx, "npm", args...)
}

func installedNPMVersion(ctx context.Context, home, pkg string) (string, error) {
	output, err := npmCommand(ctx, home, "list", "-g", "--depth=0", "--json").Output()
	var listing struct {
		Dependencies map[string]struct{ Version string }
		Error        struct{ Code string }
	}
	decodeErr := json.Unmarshal(output, &listing)
	if err != nil {
		// A fresh npm prefix may not have a global package directory yet.
		if decodeErr == nil && listing.Error.Code == "ENOENT" {
			return "", nil
		}
		return "", err
	}
	if decodeErr != nil {
		return "", decodeErr
	}
	return listing.Dependencies[pkg].Version, nil
}

func checkNPM(ctx context.Context, pkg, home string) result {
	current, err := installedNPMVersion(ctx, home, pkg)
	if err != nil {
		return result{status: "无法读取 npm 全局安装，请检查 Node.js 和 npm"}
	}
	output, err := npmCommand(ctx, home, "view", pkg+"@latest", "version", "--json").Output()
	if err != nil {
		return result{current: current, status: "无法获取 npm 最新版本"}
	}
	var next string
	if json.Unmarshal(output, &next) != nil || !npmVersion.MatchString(next) ||
		(current != "" && !npmVersion.MatchString(current)) {
		return result{current: current, status: "npm 版本信息无效"}
	}
	state := versions(ctx, npmComparableVersion(current), npmComparableVersion(next))
	state.current, state.next = current, next
	return state
}

func npmComparableVersion(version string) string {
	version, _, _ = strings.Cut(version, "+")
	return strings.Replace(version, "-", "~", 1)
}

func installNPM(ctx context.Context, task taskPlan, home string, emit func(string, string)) error {
	pkg, version := task.item.npmPackage, task.state.next
	emit("安装中", "")
	if err := stream(npmCommand(ctx, home, "install", "-g", pkg+"@"+version), emit, "安装中"); err != nil {
		return err
	}
	emit("核对版本中", "")
	actual, err := installedNPMVersion(ctx, home, pkg)
	if err != nil {
		return fmt.Errorf("安装后无法读取 npm 全局版本: %w", err)
	}
	if actual != version {
		return fmt.Errorf("安装后版本核对失败（目标 %s，实际 %s）", version, actual)
	}
	return nil
}
