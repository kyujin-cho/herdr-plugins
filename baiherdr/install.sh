#!/bin/sh
# Builds bai-herdr into ~/.local/bin and copies the bai-sessions mod into Herdr.
#   ./install.sh          CLI and mod
#   ./install.sh cli      CLI only
#   ./install.sh mod      mod only
set -eu
cd "$(dirname "$0")"
what=${1:-all}
bin_dir=${BAI_HERDR_BIN_DIR:-$HOME/.local/bin}
mods_dir=${HERDR_APP_HOME:-$HOME/.config/herdr-app}/mods

if [ "$what" = all ] || [ "$what" = cli ]; then
  command -v go >/dev/null || { echo "install.sh: Go is needed to build bai-herdr" >&2; exit 1; }
  mkdir -p "$bin_dir"
  go build -trimpath -ldflags "-s -w" -o "$bin_dir/bai-herdr.new" ./cmd/bai-herdr
  # Replace in one step: a running ProxyCommand keeps the old file.
  mv "$bin_dir/bai-herdr.new" "$bin_dir/bai-herdr"
  echo "installed $bin_dir/bai-herdr"
  case ":$PATH:" in *":$bin_dir:"*) ;; *) echo "note: $bin_dir is not on PATH" ;; esac
fi

if [ "$what" = all ] || [ "$what" = mod ]; then
  mkdir -p "$mods_dir/bai-sessions"
  cp mod/bai-sessions/main.js mod/bai-sessions/mod.json "$mods_dir/bai-sessions/"
  echo "installed $mods_dir/bai-sessions (Herdr reloads it)"
  if command -v herdr-app >/dev/null; then
    herdr-app check "$mods_dir/bai-sessions"
  fi
fi
