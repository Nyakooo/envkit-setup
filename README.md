# EnvKit

## 安装

支持 Ubuntu 24.04 / 26.04（amd64、arm64）。用普通用户运行：

```sh
curl -fsSL https://raw.githubusercontent.com/Nyakooo/envkit-setup/master/install-envkit.sh | sh
```

请确保 `~/.local/bin` 在 `PATH` 中。

## 执行

| 命令 | 用途 |
| --- | --- |
| `envkit` | 打开界面，按 `1` 管理软件，按 `2` 初始化 Ubuntu |
| `envkit update` | 更新 EnvKit 自身 |
| `envkit --version` | 查看已安装版本 |

## Ubuntu 初始化脚本的运行要求

- Ubuntu 24.04 / 26.04，推荐 GNOME 桌面。
- 支持 `amd64`、`arm64`；部分应用仅支持 `amd64`。
- 已安装 `curl`、`python3`，当前用户可使用 `sudo`。
- 在已登录桌面的终端中运行，首次运行需能访问 GitHub。

**使用普通用户运行，不要在整条命令前加 `sudo`。**

## 单独运行 Ubuntu 初始化脚本

在终端运行以下命令。安装程序会读取终端输入，退出时自动删除临时下载的脚本。也可运行 `envkit` 后按 `2` 进入 Ubuntu 初始化。

```sh
curl -fsSL --connect-timeout 8 --max-time 60 https://raw.githubusercontent.com/Nyakooo/envkit-setup/master/bootstrap.sh | sh
```

本地运行：

```sh
sh install-ubuntu.sh
```

| 步骤 | 执行内容 |
| --- | --- |
| 1. 首次运行 | 配置 GitHub hosts 和 APT 镜像，检查系统升级、清理依赖与缓存，安装所选代理工具和 Ticktop 后结束 |
| 2. 配置代理 | 打开代理工具，配置内核、订阅和节点，启动本地 HTTP/混合代理 |
| 3. 再次运行 | 输入代理端口（默认 `7890`），验证通过后继续安装其余软件和配置。输入 `r` 可重新选择并安装代理工具，配置启动后再次运行 |
| 4. 安装完成 | 查看结果汇总，保存工作后注销并重新登录 |

FlClash 默认选中，使用规则模式并关闭 TUN；Termihomo 按界面提示配置 Mihomo 内核。后续可使用任意兼容的本地代理工具。

## 安装菜单

以下是脚本的安装清单，便于查漏补缺。脚本按流程执行，不提供逐项勾选菜单。

### 网络与系统

| 项目 | 具体内容 | 执行方式 |
| --- | --- | --- |
| GitHub hosts | 从 GitHub520 获取并校验映射，更新 `/etc/hosts` | 第一阶段 |
| APT 镜像 | 清华、USTC、阿里云测速，失败回退 Ubuntu 官方源 | 第一阶段，按架构选择 |
| 系统维护 | 更新索引、升级软件包、`autoremove`、`autoclean` | 升级先询问，清理自动执行 |
| 代理工具 | FlClash / [Termihomo](https://github.com/Nyakooo/termihomo) | 二选一；FlClash 仅 `amd64` |
| 本地代理 | 连通性验证、安装进程代理变量、GNOME 系统代理 | 第二阶段 |
| Swap | `/swapfile`，内存的两倍，最低 2 GB、最高 8 GB | 自动配置；已有活动 Swap、Btrfs 或空间不足时跳过 |

### 终端与开发

| 项目 | 具体内容 | 执行方式 |
| --- | --- | --- |
| 下载与版本控制 | `curl`、`wget`、`git`、`openssh-client`、`gpg` | 自动检查安装 |
| [Ticktop](https://github.com/Nyakooo/ticktop) | 终端行情看板，安装到 `~/.local/bin/ticktop` | 代理工具之后默认安装，支持 `amd64`、`arm64` |
| 终端工具 | `zsh`、`vim`、`htop`、`fzf`、`ranger`、`net-tools`、`tmux` | 自动检查安装 |
| [Termune](https://github.com/Nyakooo/termune) | 飞牛 NAS 终端音乐播放器，安装到 `~/.local/bin/termune` | 第二阶段自动检查安装，支持 `amd64`、`arm64` |
| [Music DL CLI](https://github.com/guohuiyuan/go-music-dl) | 运行 `music-dl` 搜索和下载音乐，默认保存到 `~/Music/music-dl`，程序数据放在其中的 `data/` | EnvKit 软件列表和 Ubuntu 初始化第二阶段均可安装，支持 `amd64`、`arm64` |
| Zsh 配置 | [Starship](https://starship.rs/) 提示符（默认 `funky` 风格 `~/.config/starship.toml`）、`zsh-autosuggestions`、`zsh-syntax-highlighting`、`~/.git.plugin.zsh` | 自动配置，设为默认 Shell；支持 `amd64`、`arm64` |
| Vim 配置 | 语法高亮、行号、搜索、移动与保存快捷键 | 自动配置 |
| Git 身份 | 全局 `user.name`、`user.email` | 已配置则直接跳过，仅缺失项必填；邮箱只输入一次，使用 GitHub 已绑定邮箱或 noreply 邮箱 |
| SSH 密钥 | Ed25519 密钥，复用上述邮箱 | Git 配置完成后生成；识别到已有私钥则跳过，默认路径残留无效文件时保留并提示处理，路径和密码交互输入 |
| Node.js | nvm、最新 LTS Node.js、npm | 自动检查安装 |
| npm 工具 | `pnpm`、`http-server`、`nrm` | 全局安装，逐项检查版本 |
| DSH | DeepSeek 命令行工具，npm 包为 `@deepseek-ai/dsh` | Ubuntu 初始化第二阶段随 Node.js 环境全局安装，也可在 EnvKit 软件管理中选择安装或更新 |
| Go | Ubuntu `golang-go` 软件包 | 自动检查安装；设置 `GOPROXY=https://goproxy.cn,direct`（七牛代理）和 `GO111MODULE=on` |
| Rust | `cargo`、`rustc`、`build-essential` | 从 Ubuntu 软件源安装 |
| Docker | Docker CE、CLI、containerd、Compose、Buildx | 自动安装并启用服务；替换冲突包前询问 |
| Docker 镜像加速 | 毫秒镜像、DaoCloud、DockerProxy、1Panel、轩辕节点 | 匿名测速，选取通过校验的最快至多三个入口 |

Ticktop、Termune、Music DL CLI 和 Starship 从 GitHub Release 获取最新正式版并校验 SHA-256，重跑时检查版本，有更新先询问。

DSH 需要 Node.js 24.9.0 或更新版本和 npm。EnvKit 优先使用 nvm 的默认 Node.js，也可使用 `PATH` 中的 npm。两个入口均检查 npm 上 `latest` 标签对应的版本后全局安装。手动安装可运行 `npm install -g @deepseek-ai/dsh@latest`，安装后通过 `dsh` 启动。

Git 身份按全局配置逐项检查，已有值不询问、不覆盖。缺失时先补齐身份，再检查 SSH 密钥；邮箱只输入一次。生成密钥后，需自行将公钥添加到 GitHub，私钥保留在本机。

### 桌面应用

| 项目 | 用途 | 执行方式 |
| --- | --- | --- |
| Google Chrome Stable | 浏览器 | 自动检查安装，仅 `amd64` |
| [微信](https://linux.weixin.qq.com/) | 即时通讯 | Ubuntu 初始化自动检查安装，软件管理中也可安装和更新；支持 `amd64`、`arm64` |
| [DBX](https://github.com/t8y2/dbx) | 数据库管理客户端 | Ubuntu 初始化自动检查安装，软件管理中也可安装和更新；支持 `amd64`、`arm64`，校验 SHA-256 |
| ChatGPT | 桌面客户端 | 自动检查安装 |
| [Antigravity App](https://antigravity.google/download/) | Google 桌面客户端 | 在 ChatGPT 之后检查版本，确认后安装或更新，支持 `amd64`、`arm64` |
| [AIQuota](https://github.com/Nyakooo/ai-quota) | GNOME 顶栏额度监控，支持 ChatGPT/Codex 和 Antigravity | 在 Antigravity App 后检查版本，确认后安装或更新并校验 SHA-256，支持 GNOME Shell 50 和 `amd64`、`arm64`；安装后从应用列表打开 AIQuota，如扩展尚未被识别，先注销再登录 |
| TRAE CN | 开发工具 | 首次安装先询问 |
| [Zed](https://zed.dev/docs/installation) | 代码编辑器 | 官方安装器安装稳定版，支持 `amd64`、`arm64`；重跑检查版本，有更新先询问 |
| LocalSend | 局域网文件传输 | 自动检查安装 |
| Remmina | 远程桌面，含 RDP 和凭据存储插件 | 自动检查安装 |
| scrcpy | Android 投屏 | 自动检查安装 |
| VLC | 媒体播放 | 自动检查安装 |
| mpv | 视频与音频播放 | 自动检查安装 |
| OBS Studio | 录屏与直播，含 `obs-plugins` | 自动安装；GNOME Wayland 补齐录屏 portal |
| Flameshot | 截图 | 自动安装；GNOME 下配置快捷键并关闭截图通知 |
| Copyous | 剪贴板历史 | 安装并启用兼容的 GNOME 扩展；无匹配版本时跳过 |
| [SysBar](https://github.com/Nyakooo/sysbar) | GNOME 顶部栏资源监控 | 支持 GNOME Shell 50、`amd64` 和 `arm64`；检查正式版并校验 SHA-256，安装后启用扩展 |
| GNOME System Monitor | 系统资源监视器 | 自动检查安装 |
| WowType | Fcitx 5 中文输入法，含配置工具及兼容的 GNOME 候选词面板 | 自动安装并设为默认中文输入法；自动切换支持 GNOME/XFCE |

脚本会检查 Antigravity App 的官方 Linux 下载版本。首次安装需要确认，发现新版时会显示本地版本和可用版本，并询问是否更新。应用菜单入口为 Antigravity App。

Zed 安装到 `~/.local/zed.app/`，添加应用菜单入口和 `~/.local/bin/zed` 命令，安装后检查版本和菜单文件。运行需要支持 Vulkan 1.3 的显卡驱动；可执行 `~/.local/bin/zed --version` 检查版本，再运行 `~/.local/bin/zed` 验证图形界面。

依赖包由对应步骤安装。GNOME 扩展按当前 Shell 版本匹配；不兼容时提示跳过。

## 默认配置

| 项目 | 配置结果 |
| --- | --- |
| CapsLock / Esc | 本机键盘通过 keyd 双向互换，自动让名称含 KVM 或 GL.iNet 的键盘沿用控制端交换，无需选择。其他设备可一次性用 `ENVKIT_PASSTHROUGH_KEYBOARDS="厂商ID:产品ID"` 指定完整透传列表（空值表示全部由 Ubuntu 交换），保留已有自定义 keyd 配置；冲突时停止该项 |
| 截图 | `Ctrl+Alt+A`、`Print` 调用 Flameshot，移除这两个按键的冲突绑定 |
| 剪贴板 | `Super+V` 打开 Copyous，隐藏顶部栏图标 |
| 输入法 | 英文键盘 + WowType，默认 `Ctrl+空格` 切换中英文；保留已有输入法软件包和词库 |
| Zsh 别名 | `ra` → ranger，`ter` → `~/.local/bin/termihomo`，`tick` → `~/.local/bin/ticktop` |
| 标准目录 | 桌面、下载、文档、图片、音乐、视频、模板、公共目录改为英文名，迁移内容并更新书签；不改变系统语言 |
| Docker 权限 | 当前用户加入 `docker` 组；其他已打开的终端需注销重登录后生效 |

标准目录迁移遇到同名文件冲突时停止该项；自定义目录及符号链接保持原样。第二阶段全部成功后自动进入 Zsh，输入 `exit` 返回原终端。

## 更新与重跑

| 本地状态 | 处理方式 |
| --- | --- |
| 未安装 | 自动安装；TRAE CN 除外，先询问 |
| 已是最新版或更高版本 | 跳过安装 |
| 有更新 | 显示版本差异，询问 `[Y/n]` |
| 无法获取或比较版本 | 报告失败，保留已有安装 |

配置按实际状态检查，必要时重新应用上述默认值。每次运行结束列出成功、失败、跳过及本次安装和更新明细。

关键前置步骤失败会停止流程；独立项目失败后继续其他项目。处理错误后重新运行同一命令即可，无需删除阶段状态。

## 使用注意

- 同一用户一次只能运行一个初始化实例，退出后自动释放锁。
- 本脚本会修改系统软件源、桌面配置和用户配置，建议先保存工作。
- GNOME 设置需要可用的桌面会话总线；出现 dconf / D-Bus 警告时，检查对应设置是否实际生效。
- Copyous 会在本机保存剪贴板历史，请按需设置敏感应用排除规则。
- Docker 测速绕过当前 Shell 的 HTTP 代理直连候选服务；`docker` 组具有管理宿主机的权限。
- 首次截图或 OBS 屏幕捕获可能需要系统授权；输入法、顶部栏及新扩展需注销重登录。
- 不支持休眠恢复；完整安装仍需在目标 Ubuntu 桌面上验收。

## 备份与恢复

状态目录：`~/.local/state/ubuntu-init/`。首次备份保留，重跑不覆盖。

| 内容 | 位置 |
| --- | --- |
| 用户配置、快捷键备份 | `~/.local/state/ubuntu-init/desktop-backup/` |
| 原 APT 源 | `~/.local/state/ubuntu-init/ubuntu.sources.original` |
| 原 hosts | `/etc/hosts.before-ubuntu-init` |
| 原 Docker 配置 | `/etc/docker/daemon.json.before-ubuntu-init` |
| Docker 镜像测速结果 | `~/.local/state/ubuntu-init/docker-mirror-probe.json` |
| Flameshot 日志 | `~/.cache/flameshot/shortcut.log`（遵循 `XDG_CACHE_HOME`） |

用户文件备份按相对家目录的路径保存；`.absent` 表示原文件不存在。JSON 设置备份需按对应设置项恢复，不能直接覆盖 dconf 数据库。

恢复 APT 源（备份存在时）：

```sh
sudo cp -a "$HOME/.local/state/ubuntu-init/ubuntu.sources.original" /etc/apt/sources.list.d/ubuntu.sources
sudo apt-get update
```

若原本没有 `ubuntu.sources`，删除脚本新建的该文件后刷新索引。GNOME 系统代理可在“设置 → 网络 → 网络代理”中关闭；脚本导出的代理变量只影响安装进程及其子进程。

## 开发验证

```sh
sh -n install-ubuntu.sh
python3 -m unittest discover -s tests -v
```

测试使用临时目录和模拟命令，不运行整机安装。部分桌面测试需要系统 Python 的 `gi`、`psutil` 及 Fcitx 5 desktop 文件。

## EnvKit 界面操作

- 打开时自动检查软件列表，逐项显示结果。APT 项读取系统的候选版本，可按 `R` 刷新 APT 索引后重新检查。
- `1` 打开软件管理，`2` 打开 Ubuntu 初始化。初始化从开始就显示当前阶段的完整步骤清单，并更新每项状态。失败时会在清单下方显示原因，确认和密码等交互仍在界面内完成。按 `F2` 查看日志，按 Ctrl+C 中断初始化。初始化结束后，按 `F3` 查看失败项目及原因。
- 软件管理打开后并行检查清单中的所有软件，列表按软件名 A–Z、0–9 排列，显示当前版本、可用版本和执行状态。可更新项的名称和「更新」按钮以黄色粗体显示。按 `Ctrl+U` / `Ctrl+D` 向上 / 向下移动半页，按 `gg` / `G` 跳到首项 / 末项。按 `/` 输入软件名实时定位，`Enter` 确认，`Esc` 取消，`n` / `N` 跳到下一个 / 上一个匹配。检查完成后，按 `b` 更新全部可更新项，或用空格勾选后按 `b` 更新所选项。`Enter` 查看详情，可单独更新或安装。`t` 重试本次失败项。`r` 重新检查，`R` 刷新 APT 索引，`F2` 查看日志。
- 软件管理与 Ubuntu 初始化共用 GitHub 版本清单。列表按 `r` 刷新清单，详情页按 `r` 直接检查当前软件的上游版本。`envkit update` 也直接检查自身版本。
- 下载最多四路并行。独立二进制可并行替换，每个 APT 软件包下载就绪后进入串行安装队列，逐项核对已安装版本。Ubuntu 初始化仍按代理、软件源和系统配置的依赖顺序执行，日常批量更新从软件管理页发起。

本地开发使用 `go run ./tui`，构建使用 `go build -o envkit ./tui`。发布流程由 `vX.Y.Z` tag 触发。

## GitHub 版本清单

[清单工作流](.github/workflows/manifest.yml) 每小时运行，检查各仓库的最新正式版，验证架构、官方地址和 SHA-256 后向独立分支 `envkit-manifest` 写入 [manifest.json](https://raw.githubusercontent.com/Nyakooo/envkit-setup/envkit-manifest/manifest.json)。nvm 和 Zed 只使用版本号。单个仓库暂不可用或上传未完成时保留上次有效记录和检查时间。内容不变时，距上次记录满 90 分钟才更新时间。首次部署可手动运行工作流，其他仓库发布后也可发送 `refresh-manifest` 类型的 repository dispatch 事件。

客户端无需配置 GitHub Token。清单存放在 `~/.cache/envkit/manifest.json`，30 分钟内复用。单项检查时间超过 3 小时、清单缺失或校验失败时，按需回退到 GitHub API。软件管理还会复用 30 分钟内的单项 API 缓存。过期记录不用于决定安装或更新。安装包仍从上游下载。

遇到 GitHub 限流时，软件管理和初始化脚本共享 `~/.cache/envkit/github-retry-at` 中的恢复时间，暂停 API 回退，清单和其他软件源仍可用。普通权限错误不会触发全局暂停。
