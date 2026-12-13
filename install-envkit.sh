#!/bin/sh

(
  set -eu
  case "$(uname -s):$(uname -m)" in
    Linux:x86_64) asset=envkit-linux-amd64 ;;
    Linux:aarch64) asset=envkit-linux-arm64 ;;
    *) printf '%s\n' 'EnvKit 支持 Linux amd64 和 arm64。' >&2; exit 1 ;;
  esac

  bin_dir="$HOME/.local/bin"
  mkdir -p "$bin_dir"
  tmp=$(mktemp -d "$bin_dir/.envkit-install.XXXXXX")
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM
  cd "$tmp"

  release=https://github.com/Nyakooo/envkit-setup/releases/latest/download
  curl -fsSL --connect-timeout 8 --max-time 120 "$release/$asset" -o "$asset"
  curl -fsSL --connect-timeout 8 --max-time 30 "$release/SHA256SUMS" -o SHA256SUMS
  awk -v asset="$asset" '$2 == asset { print }' SHA256SUMS > checksum
  sha256sum --check --status checksum || {
    printf '%s\n' 'EnvKit 下载文件的 SHA-256 校验失败。' >&2
    exit 1
  }
  chmod 755 "$asset"
  mv -fT "$asset" "$bin_dir/envkit"

  printf 'EnvKit 已安装到 %s\n' "$bin_dir/envkit"
  printf '%s\n' '运行 envkit 并按 1，可在软件管理中安装或更新 DSH。'
  case ":$PATH:" in
    *":$bin_dir:"*) ;;
    *) printf '%s\n' '请将 ~/.local/bin 加入 PATH。' ;;
  esac
)
