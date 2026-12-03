#!/bin/sh

(
  script=$(mktemp) || exit 1
  trap 'rm -f "$script"' EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM

  curl -fsSL --connect-timeout 8 --max-time 60 \
    https://raw.githubusercontent.com/Nyakooo/envkit-setup/master/install-ubuntu.sh \
    -o "$script" &&
    [ -s "$script" ] &&
    sh "$script"
) </dev/tty
