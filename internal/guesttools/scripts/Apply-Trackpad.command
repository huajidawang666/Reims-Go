#!/bin/bash
# Only present on media explicitly prepared with touchpad support.
set -euo pipefail
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
label=org.reims-go.touch
target=
prefix=
src=/Volumes/REIMSTOOLS
conf="$HOME/Library/Application Support/ReimsGuestTools/config"
if [[ "${1:-}" == --offline ]]; then
    [[ $EUID == 0 && -n "$2" && "$2" != / ]] || exit 1
    target=$2
    src=$3
    prefix=$4
    conf="$src/${prefix}config"
elif [[ $EUID != 0 ]]; then
    [[ -r "$conf" ]] || { echo 'Install Guest Tools first.' >&2; exit 1; }
    # Parse credentials as the login user. Never source the user's config as root.
    sudo -v
    exec sudo /bin/bash "$src/Apply-Trackpad.command" --live <"$conf"
elif [[ "${1:-}" == --live ]]; then
    conf=/dev/stdin
else
    exit 1
fi
port= token=
while IFS= read -r line; do
    case "$line" in
        REIMS_HOST_PORT=*) port=${line#*=} ;;
        REIMS_TOKEN=*) token=${line#*=} ;;
    esac
done <"$conf"
port=${port#\'}; port=${port%\'}
token=${token#\'}; token=${token%\'}
[[ "$port" =~ ^[1-9][0-9]{0,4}$ && "$token" =~ ^[0-9a-f]{64}$ ]] && ((port<=65535)) || exit 1
parent="$target/Library/PrivilegedHelperTools"
base="$parent/$label"
plist="$target/Library/LaunchDaemons/$label.plist"
if [[ -e "$base" || -e "$plist" || -L "$base" || -L "$plist" ]]; then
    [[ -z "$target" && -f "$base/managed-v1" && -f "$plist" && ! -L "$base" && ! -L "$plist" ]] || {
        echo 'Existing receiver was left untouched.' >&2
        exit 1
    }
fi
if [[ -z "$target" ]]; then
    /usr/sbin/ioreg -r -c ReimsTrackpad -w0 | grep 'class ReimsTrackpad,' >/dev/null || {
        echo 'Trackpad driver unavailable. Enable gestures and cold boot first.' >&2
        exit 1
    }
fi
umask 022
mkdir -p "$parent" "$target/Library/LaunchDaemons"
umask 077
stage=$(mktemp -d "$parent/.touch.XXXXXX")
old=0
published=0
rollback() {
    rc=$?
    trap - EXIT
    set +e
    if ((published)); then
        if [[ -z "$target" ]]; then launchctl bootout "system/$label" 2>/dev/null; fi
        mv "$base" "$stage/failed"
        rm -f "$plist"
    fi
    if ((old)); then
        mv "$stage/old" "$base" && cp -p "$stage/old.plist" "$plist" || { echo "Restore from $stage" >&2; exit 1; }
        launchctl bootstrap system "$plist"
    fi
    rm -rf "$stage"
    exit "$rc"
}
trap rollback EXIT
mkdir "$stage/new"
for f in reims-touchd run.sh session.sh; do
    install -m 700 "$src/$prefix$f" "$stage/new/$f"
done
install -m 644 "$src/$prefix$label.plist" "$stage/new.plist"
plutil -lint "$stage/new.plist"
printf '%s\n' "$port" >"$stage/new/port"
printf 'Authorization: Bearer %s\n' "$token" >"$stage/new/header"
touch "$stage/new/managed-v1"
if [[ -d "$base" ]]; then
    cp -p "$plist" "$stage/old.plist"
    if launchctl print "system/$label" >/dev/null 2>&1; then launchctl bootout "system/$label"; fi
    mv "$base" "$stage/old"
    old=1
fi
if [[ -z "$target" ]]; then "$stage/new/reims-touchd" </dev/null; fi
mv "$stage/new" "$base"
published=1
mv "$stage/new.plist" "$plist"
if [[ -z "$target" ]]; then launchctl bootstrap system "$plist"; fi
trap - EXIT
rm -rf "$stage"
echo 'Reims touch receiver installed.'
