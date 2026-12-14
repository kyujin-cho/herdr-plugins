#!/bin/sh
# Install ai-quota: the CLI into ~/.local/bin, plus the Herdr mod and/or the Rex module.
#   ./install.sh          herdr (and rex, if Rex is installed)
#   ./install.sh herdr    Herdr mod only
#   ./install.sh rex      Rex module only
set -eu

here=$(cd "$(dirname "$0")" && pwd)
bin_dir=${AI_QUOTA_BIN_DIR:-"$HOME/.local/bin"}
targets=${1:-auto}

mkdir -p "$bin_dir"
ln -sf "$here/bin/ai-quota" "$bin_dir/ai-quota"
echo "installed $bin_dir/ai-quota"

install_herdr() {
  herdr_home=${HERDR_APP_HOME:-"$HOME/.config/herdr-app"}
  dest="$herdr_home/mods/ai-quota"
  mkdir -p "$dest"
  # Copied, not linked: Herdr hot-reloads files saved inside its mods folder.
  cp "$here/herdr/ai-quota/main.js" "$here/herdr/ai-quota/mod.json" "$here/herdr/ai-quota/"*.svg "$dest/"
  if command -v herdr-app >/dev/null 2>&1; then herdr-app check "$dest"; fi
  # The "Herdr + AI Quota" layout: Herdr's main layout with the quota as a right sidebar.
  # Added only if absent: once there it is the person's own layout.
  if [ ! -e "$herdr_home/layouts/main-quota.json" ]; then
    cp "$here/herdr/layouts/main-quota.json" "$herdr_home/layouts/"
    echo "added layout: $herdr_home/layouts/main-quota.json (switch with ctrl-shift-l)"
  fi
  echo "installed Herdr mod: $dest (palette: \"AI Quota\")"
}

install_rex() {
  rex_dir=${XDG_CONFIG_HOME:-"$HOME/.config"}/rex
  mkdir -p "$rex_dir"
  ln -sf "$here/rex/ai-quota.lua" "$rex_dir/ai-quota.lua"
  init="$rex_dir/init.lua"
  if ! grep -qs 'require("ai-quota")' "$init"; then
    printf '\nrequire("ai-quota")\n' >> "$init"
    echo "added require(\"ai-quota\") to $init"
  fi
  if command -v rex >/dev/null 2>&1; then rex config check >/dev/null && rex config reload; fi
  echo "installed Rex module: $rex_dir/ai-quota.lua (cmd+shift+u)"
}

case "$targets" in
  herdr) install_herdr ;;
  rex) install_rex ;;
  auto)
    install_herdr
    if command -v rex >/dev/null 2>&1; then install_rex; fi ;;
  *) echo "usage: $0 [herdr|rex]" >&2; exit 2 ;;
esac
