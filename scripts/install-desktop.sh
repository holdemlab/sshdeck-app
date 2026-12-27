#!/usr/bin/env bash
# Adds sshdeck to the application menu: a .desktop file and the icon, in the
# user's own data directory.
#
#   scripts/install-desktop.sh [--bin PATH] [--uninstall]
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

usage() {
  echo "usage: $0 [--bin PATH] [--uninstall]" >&2
  exit 2
}

bin="$root/bin/sshdeck-app" uninstall=0
while (($#)); do
  case $1 in
    --uninstall) uninstall=1 ;;
    --bin)
      (($# >= 2)) || usage
      bin=$2
      shift
      ;;
    *) usage ;;
  esac
  shift
done

id=io.github.holdemlab.sshdeck
sizes=(32 48 64 128 256)
data="${XDG_DATA_HOME:-$HOME/.local/share}"
entry="$data/applications/$id.desktop"
files=("$entry")
for n in "${sizes[@]}"; do
  files+=("$data/icons/hicolor/${n}x$n/apps/$id.png")
done

if ((uninstall)); then
  for file in "${files[@]}"; do
    if [[ -e $file || -L $file ]]; then
      rm -f -- "$file"
      printf '%s\n' "$file"
    fi
  done
  exit 0
fi

# Exec holds the path in quotes: these characters would need escaping there.
[[ $bin == /* ]] || usage
for c in '"' '`' '$' '\' '%' $'\n'; do
  [[ $bin != *"$c"* ]] || usage
done
if [[ ! -f $bin || ! -x $bin ]]; then
  echo "no executable at $bin: build it with scripts/build-linux.sh" >&2
  exit 1
fi

for n in "${sizes[@]}"; do
  file="$data/icons/hicolor/${n}x$n/apps/$id.png"
  mkdir -p "${file%/*}"
  install -m 0644 "$root/build/linux/icons/$n.png" "$file"
done
mkdir -p "${entry%/*}"
cat >"$entry" <<ENTRY
[Desktop Entry]
Type=Application
Name=sshdeck
GenericName=SSH manager
GenericName[uk]=Менеджер SSH
Comment=SSH sessions, keys and tunnels in tabs
Comment[uk]=SSH-сесії, ключі й тунелі у вкладках
Exec="$bin"
Icon=$id
Terminal=false
Categories=Network;RemoteAccess;
StartupWMClass=$id
ENTRY
chmod 0644 "$entry"
touch "$data/icons/hicolor"
printf '%s\n' "${files[@]}"
