package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

type entry struct {
	name, pkg, repo, file, binary, member, versionArg string
	npmPackage                                        string
	pattern                                           *regexp.Regexp
	amd64Only                                         bool
}

var archName = map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
var catalog = []entry{
	{name: "Mole", binary: "mo", versionArg: "--version"},
	{name: "Termune", repo: "Nyakooo/termune", file: "termune-" + archName + "-unknown-linux-gnu", binary: "termune", versionArg: "--version"},
	{name: "Ticktop", repo: "Nyakooo/ticktop", file: "ticktop-" + archName + "-unknown-linux-musl.tar.gz", binary: "ticktop", member: "ticktop", versionArg: "--version"},
	{name: "Termihomo", repo: "Nyakooo/termihomo", file: "termihomo-linux-" + runtime.GOARCH + ".tar.gz", binary: "termihomo", member: "termihomo", versionArg: "version"},
	{name: "Starship", repo: "starship/starship", file: "starship-" + archName + "-unknown-linux-musl.tar.gz", binary: "starship", member: "starship", versionArg: "--version"},
	{name: "Chrome", pkg: "google-chrome-stable", amd64Only: true},
	{name: "ChatGPT", pkg: "chatgpt"},
	{name: "WeChat", pkg: "wechat"},
	{name: "DBX", pkg: "dbx", repo: "t8y2/dbx", pattern: regexp.MustCompile(`^DBX_[0-9]+\.[0-9]+\.[0-9]+_` + runtime.GOARCH + `\.deb$`)},
	{name: "Antigravity", pkg: "antigravity"},
	{name: "SysBar", pkg: "sysbar", repo: "Nyakooo/sysbar", pattern: regexp.MustCompile(`^sysbar_[0-9]+\.[0-9]+\.[0-9]+_` + runtime.GOARCH + `\.deb$`)},
	{name: "AIQuota", pkg: "ai-quota", repo: "Nyakooo/ai-quota", pattern: regexp.MustCompile(`^ai-quota_[^/]+_` + runtime.GOARCH + `\.deb$`)},
	{name: "TRAE CN", pkg: "trae-cn"},
	{name: "LocalSend", pkg: "localsend", repo: "localsend/localsend", pattern: regexp.MustCompile(map[string]string{"amd64": `linux-x86-64\.deb$`, "arm64": `linux-(aarch64|arm-?64)\.deb$`}[runtime.GOARCH])},
	{name: "Music DL CLI", repo: "guohuiyuan/go-music-dl", file: "go-music-dl_linux_" + runtime.GOARCH + ".tar.gz", binary: "music-dl", member: "music-dl", versionArg: "--version"},
	{name: "WowType", pkg: "wowtype", repo: "Gloridust/WowType"},
	{name: "Docker CE", pkg: "docker-ce"},
	{name: "Docker CLI", pkg: "docker-ce-cli"},
	{name: "Docker Compose", pkg: "docker-compose-plugin"},
	{name: "Docker Buildx", pkg: "docker-buildx-plugin"},
	{name: "containerd", pkg: "containerd.io"},
	{name: "Go", pkg: "golang-go"},
	{name: "DSH", npmPackage: "@deepseek-ai/dsh"},
	{name: "Rust", pkg: "rustc"},
	{name: "Cargo", pkg: "cargo"},
	{name: "Zsh", pkg: "zsh"},
	{name: "Zsh Autosuggestions", pkg: "zsh-autosuggestions"},
	{name: "Zsh Syntax Highlighting", pkg: "zsh-syntax-highlighting"},
	{name: "Vim", pkg: "vim"},
	{name: "Git", pkg: "git"},
	{name: "OpenSSH", pkg: "openssh-client"},
	{name: "curl", pkg: "curl"},
	{name: "wget", pkg: "wget"},
	{name: "htop", pkg: "htop"},
	{name: "fzf", pkg: "fzf"},
	{name: "ranger", pkg: "ranger"},
	{name: "tmux", pkg: "tmux"},
	{name: "Net-tools", pkg: "net-tools"},
	{name: "OBS Studio", pkg: "obs-studio"},
	{name: "Flameshot", pkg: "flameshot"},
	{name: "Remmina", pkg: "remmina"},
	{name: "scrcpy", pkg: "scrcpy"},
	{name: "VLC", pkg: "vlc"},
	{name: "mpv", pkg: "mpv"},
	{name: "GNOME System Monitor", pkg: "gnome-system-monitor"},
}

type result struct {
	current, next, status string
	update                bool
	asset                 asset
}

var numericVersion = regexp.MustCompile(`[0-9]+\.[0-9]+\.[0-9]+`)

func compare(ctx context.Context, current, next string) bool {
	return exec.CommandContext(ctx, "dpkg", "--compare-versions", current, "lt", next).Run() == nil
}

func (e entry) releasePattern(ubuntu string) *regexp.Regexp {
	if e.pkg == "wowtype" {
		return regexp.MustCompile(`^wowtype_[^/]+_ubuntu` + regexp.QuoteMeta(ubuntu) + `_` + runtime.GOARCH + `\.deb$`)
	}
	return e.pattern
}

func check(ctx context.Context, e entry, home, ubuntu string) result {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if e.amd64Only && runtime.GOARCH != "amd64" {
		return result{status: "架构不支持"}
	}
	if e.npmPackage != "" {
		return checkNPM(ctx, e.npmPackage, home)
	}
	if e.pkg != "" {
		info, _ := exec.CommandContext(ctx, "dpkg-query", "-W", "-f=${db:Status-Status}\t${Version}", e.pkg).Output()
		status, current, _ := strings.Cut(string(info), "\t")
		if status != "installed" {
			current = ""
		}
		if e.repo != "" || e.pkg == "chatgpt" || e.pkg == "wechat" {
			var next string
			var bundle asset
			var err error
			if e.pkg == "wechat" {
				arch := map[string]string{"amd64": "x86_64", "arm64": "arm64"}[runtime.GOARCH]
				if arch == "" {
					return result{current: current, status: "架构不支持"}
				}
				next, bundle, err = wechatLatest(ctx, "https://dldir1v6.qq.com/weixin/Universal/Linux/WeChatLinux_"+arch+".deb")
			} else if e.pkg == "chatgpt" {
				next, bundle, err = chatGPTLatest(ctx)
			} else {
				next, bundle, err = latest(ctx, e.repo, e.file, e.releasePattern(ubuntu))
				if err == nil && e.pkg == "dbx" {
					if bundle.Name != "DBX_"+next+"_"+runtime.GOARCH+".deb" {
						err = fmt.Errorf("DBX 正式版安装包版本不匹配")
					} else {
						next, _, err = remoteDebLatest(ctx, bundle.URL, "dbx", "DBX")
					}
				}
			}
			if err != nil {
				return result{current: current, status: err.Error()}
			}
			state := versions(ctx, current, next)
			state.asset = bundle
			return state
		}
		command := exec.CommandContext(ctx, "apt-cache", "policy", e.pkg)
		command.Env = append(os.Environ(), "LC_ALL=C")
		data, err := command.Output()
		if err != nil {
			return result{current: current, status: "APT 检查失败"}
		}
		for _, line := range strings.Split(string(data), "\n") {
			candidate, ok := strings.CutPrefix(strings.TrimSpace(line), "Candidate:")
			if ok && strings.TrimSpace(candidate) != "(none)" {
				return versions(ctx, current, strings.TrimSpace(candidate))
			}
		}
		return result{current: current, status: "APT 源无候选版本"}
	}
	current := ""
	launcher := filepath.Join(home, ".local", "bin", e.binary)
	binary := launcher
	if e.binary == "music-dl" {
		binary = filepath.Join(filepath.Dir(launcher), ".music-dl")
	}
	if _, err := os.Stat(binary); os.IsNotExist(err) {
		binary = ""
		if e.binary != "music-dl" {
			binary, _ = exec.LookPath(e.binary)
		}
	}
	if binary != "" {
		output, err := exec.CommandContext(ctx, binary, e.versionArg).CombinedOutput()
		current = numericVersion.FindString(string(output))
		if err != nil || current == "" {
			return result{status: "无法读取本地版本"}
		}
	}
	if e.binary == "mo" {
		output, err := runMoleInstaller(ctx, home, "--latest")
		next := strings.TrimSpace(output)
		if err != nil {
			return result{current: current, status: err.Error()}
		}
		if numericVersion.FindString(next) != next || next == "" {
			return result{current: current, status: "Mole 版本信息无效"}
		}
		return versions(ctx, current, next)
	}
	next, bundle, err := latest(ctx, e.repo, e.file, e.pattern)
	if err != nil {
		return result{current: current, status: err.Error()}
	}
	state := versions(ctx, current, next)
	state.asset = bundle
	if e.binary == "music-dl" && current == next {
		script, err := os.ReadFile(launcher)
		if os.IsNotExist(err) || err == nil && string(script) != musicDLLauncher {
			state.update = true
			state.status = "启动脚本可更新"
		}
	}
	if e.binary == "starship" && current == next {
		if status := starshipConfigStatus(home); status != "" {
			state.update = true
			state.status = status
		}
	}
	return state
}

func versions(ctx context.Context, current, next string) result {
	state := result{current: current, next: next, status: "已是最新"}
	if current == "" {
		state.status = "未安装"
	} else if compare(ctx, current, next) {
		state.update = true
		state.status = "可更新"
	}
	return state
}

func releaseInstall(ctx context.Context, e entry, state result, home string, progress func(int64, int64)) error {
	if e.binary == "mo" {
		if _, err := runMoleInstaller(ctx, home, "--version", state.next); err != nil {
			return err
		}
		output, err := exec.CommandContext(ctx, filepath.Join(home, ".local", "bin", "mo"), "--version").Output()
		if err != nil || numericVersion.FindString(string(output)) != state.next {
			return fmt.Errorf("Mole 安装后版本校验失败")
		}
		return nil
	}
	if e.binary == "starship" && state.current == state.next &&
		(state.status == "主题配置可更新" || state.status == starshipOverwriteStatus) {
		return ensureStarshipConfig(home)
	}
	dir, err := os.MkdirTemp("", "envkit-download-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	payload := filepath.Join(dir, "payload")
	if err := download(ctx, state.asset, payload, progress); err != nil {
		return err
	}
	target := filepath.Join(home, ".local", "bin", e.binary)
	binary := target
	if e.binary == "music-dl" {
		binary = filepath.Join(filepath.Dir(target), ".music-dl")
	}
	staged, err := stageBinary(payload, e.member, binary)
	if err != nil {
		return err
	}
	defer os.Remove(staged)
	output, err := exec.CommandContext(ctx, staged, e.versionArg).CombinedOutput()
	if err != nil || numericVersion.FindString(string(output)) != state.next {
		return fmt.Errorf("二进制版本校验失败")
	}
	if e.binary != "music-dl" {
		if err := os.Rename(staged, target); err != nil {
			return err
		}
		if e.binary == "starship" {
			return ensureStarshipConfig(home)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Join(home, "Music", "music-dl"), 0755); err != nil {
		return err
	}
	launcher := filepath.Join(dir, "launcher")
	if err := os.WriteFile(launcher, []byte(musicDLLauncher), 0600); err != nil {
		return err
	}
	stagedLauncher, err := stageBinary(launcher, "", target)
	if err != nil {
		return err
	}
	defer os.Remove(stagedLauncher)
	if err := os.Rename(staged, binary); err != nil {
		return err
	}
	return os.Rename(stagedLauncher, target)
}

func runMoleInstaller(ctx context.Context, home string, args ...string) (string, error) {
	dir, err := os.MkdirTemp("", "envkit-mole-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "install.sh")
	const url = "https://raw.githubusercontent.com/tw93/Mole/linux/install.sh"
	if out, err := exec.CommandContext(ctx, "curl", "-fsSL", "--connect-timeout", "8", "-o", script, url).CombinedOutput(); err != nil {
		return "", fmt.Errorf("Mole 安装器下载失败：%s (%w)", strings.TrimSpace(string(out)), err)
	}
	cmd := exec.CommandContext(ctx, "bash", append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(), "HOME="+home)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("Mole 安装器执行失败：%s (%w)", strings.TrimSpace(stderr.String()+" "+string(output)), err)
	}
	return string(output), nil
}

const musicDLLauncher = `#!/bin/sh
music_dir="$HOME/Music/music-dl"
mkdir -p "$music_dir" && cd "$music_dir" || exit 1
case "${1-}" in
  ''|-*) exec "$HOME/.local/bin/.music-dl" --outdir "$music_dir" "$@" ;;
  *) exec "$HOME/.local/bin/.music-dl" "$@" ;;
esac
`

const starshipManagedPrefix = "# Managed by EnvKit"
const starshipOverwriteStatus = "主题配置可覆盖（备份为 .bak）"

const starshipFunkyConfig = `# Managed by EnvKit (funky theme)
add_newline = false

format = """
╭─$directory─$username$hostname$status$git_branch$git_status
╰─$character"""

[directory]
truncation_length = 0
truncate_to_repo = false
style = "none"
format = '[\[](blue)[$path]($style)[\]](blue)'

[username]
show_always = true
style_user = "none"
style_root = "bold red"
format = '[\[](blue)[$user]($style_user)'

[hostname]
ssh_only = false
style = "none"
format = '@[$hostname]($style)[\]](blue)'

[status]
disabled = false
style = "none"
format = '─[\[](blue)[$status]($style)[\]](blue)'
success_symbol = "0"

[git_branch]
style = "none"
format = '─[\[](blue)[$branch]($style)[\]](blue)'

[git_status]
style = "yellow"
format = '([ $all_status$ahead_behind]($style))'

[character]
success_symbol = '[\[](blue)[:\)](green)[\]](blue) %'
error_symbol = '[\[](blue)[:\(](red)[\]](blue) %'
`

func starshipConfigPath(home string) string {
	if config := os.Getenv("XDG_CONFIG_HOME"); config != "" {
		return filepath.Join(config, "starship.toml")
	}
	return filepath.Join(home, ".config", "starship.toml")
}

func starshipConfigStatus(home string) string {
	data, err := os.ReadFile(starshipConfigPath(home))
	if os.IsNotExist(err) {
		return "主题配置可更新"
	}
	if err != nil {
		return ""
	}
	content := string(data)
	if !strings.HasPrefix(content, starshipManagedPrefix) {
		return starshipOverwriteStatus
	}
	if content != starshipFunkyConfig {
		return "主题配置可更新"
	}
	return ""
}

func ensureStarshipConfig(home string) error {
	cfg := starshipConfigPath(home)
	if data, err := os.ReadFile(cfg); err == nil {
		content := string(data)
		if content == starshipFunkyConfig {
			return nil
		}
		if !strings.HasPrefix(content, starshipManagedPrefix) {
			if err := os.WriteFile(cfg+".bak", data, 0644); err != nil {
				return err
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(cfg)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".envkit-starship-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	keep := false
	defer func() {
		tmp.Close()
		if !keep {
			os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.WriteString(starshipFunkyConfig); err != nil {
		return err
	}
	if err := tmp.Chmod(0644); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, cfg); err != nil {
		return err
	}
	keep = true
	return nil
}

const chatGPTRepository = "https://persistent.oaistatic.com/codex-app-prod/linux/deb"

func wechatLatest(ctx context.Context, url string) (string, asset, error) {
	return remoteDebLatest(ctx, url, "wechat", "微信")
}

func remoteDebLatest(ctx context.Context, url, pkg, label string) (string, asset, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", asset{}, err
	}
	request.Header.Set("Range", "bytes=0-1048575")
	response, err := client.Do(request)
	if err != nil {
		return "", asset{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusPartialContent {
		return "", asset{}, fmt.Errorf("%s 包头查询失败：%s", label, response.Status)
	}
	file, err := os.CreateTemp("", "envkit-wechat-header-*")
	if err != nil {
		return "", asset{}, err
	}
	defer os.Remove(file.Name())
	_, err = io.Copy(file, io.LimitReader(response.Body, 1<<20))
	closeErr := file.Close()
	if err != nil {
		return "", asset{}, err
	}
	if closeErr != nil {
		return "", asset{}, closeErr
	}
	output, err := exec.CommandContext(ctx, "dpkg-deb", "-f", file.Name(), "Package", "Version", "Architecture").Output()
	if err != nil {
		return "", asset{}, fmt.Errorf("%s 包头无效：%w", label, err)
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(output), "\n") {
		if key, value, ok := strings.Cut(line, ": "); ok {
			fields[key] = value
		}
	}
	version := fields["Version"]
	if fields["Package"] != pkg || fields["Architecture"] != runtime.GOARCH || exec.CommandContext(ctx, "dpkg", "--validate-version", version).Run() != nil {
		return "", asset{}, fmt.Errorf("%s 包头信息不匹配", label)
	}
	return version, asset{URL: url}, nil
}

var packagePath = regexp.MustCompile(`^pool/main/c/chatgpt/[A-Za-z0-9_./+~-]+\.deb$`)

func chatGPTLatest(ctx context.Context) (string, asset, error) {
	response, err := get(ctx, chatGPTRepository+"/dists/stable/main/binary-"+runtime.GOARCH+"/Packages")
	if err != nil {
		return "", asset{}, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return "", asset{}, err
	}
	var next string
	var bundle asset
	for _, stanza := range strings.Split(string(data), "\n\n") {
		fields := map[string]string{}
		for _, line := range strings.Split(stanza, "\n") {
			if key, value, ok := strings.Cut(line, ": "); ok {
				fields[key] = value
			}
		}
		if fields["Package"] != "chatgpt" || fields["Architecture"] != runtime.GOARCH {
			continue
		}
		filename := fields["Filename"]
		version := fields["Version"]
		digest := "sha256:" + fields["SHA256"]
		if !packagePath.MatchString(filename) || path.Clean(filename) != filename || !digestPattern.MatchString(digest) ||
			exec.CommandContext(ctx, "dpkg", "--validate-version", version).Run() != nil {
			return "", asset{}, fmt.Errorf("ChatGPT 仓库元数据无效")
		}
		if next == "" || compare(ctx, next, version) {
			next = version
			bundle = asset{URL: chatGPTRepository + "/" + filename, Digest: digest}
		}
	}
	if next == "" {
		return "", asset{}, fmt.Errorf("ChatGPT 仓库没有对应架构的候选版本")
	}
	return next, bundle, nil
}
