#!/bin/sh
# Reims Guest Tools agent: clipboard, WebDAV shares, read-only Windows drives, prevent-sleep, timezone sync.
set -u

# Force UTF-8 for macOS pbpaste/pbcopy under launchd (otherwise Simplified
# Chinese macOS defaults __CF_USER_TEXT_ENCODING to GB18030/GBK, causing
# mojibake when decoded as UTF-8 on Windows).
export LANG="en_US.UTF-8"
export LC_ALL="en_US.UTF-8"
export __CF_USER_TEXT_ENCODING="0x$(printf '%X' "$(id -u)"):0x08000100:0x08000100"

APP_DIR="$HOME/Library/Application Support/ReimsGuestTools"
CONF="$APP_DIR/config"
SHARE_SYNC="$HOME/ReimsShare"
SHARE_MOUNT="$HOME/ReimsShareMount"
DROP_MOUNT="$HOME/Library/Caches/ReimsDropMount"
DROP_CACHE="$HOME/Library/Caches/ReimsDropCache"
CLIP_CACHE="$APP_DIR/clipboard-files"
DRIVE_MOUNT_ROOT="$HOME/ReimsWindowsDrives"
FOLDER_MOUNT_ROOT="$HOME/ReimsSharedFolders"
FOLDER_MODE_DIR="$APP_DIR/folder_modes"
FOLDER_DESKTOP_LINK="$HOME/Desktop/ReimsSharedFolders"
DESKTOP_LINK="$HOME/Desktop/ReimsShare"
TMP_DIR="$APP_DIR/tmp"
INJECT_LOCK="$TMP_DIR/injecting"
DROP_INJECT_LOCK="$TMP_DIR/drop-injecting"
CLIP_LOCK="$TMP_DIR/clip.lock"
mkdir -p "$APP_DIR" "$SHARE_SYNC" "$SHARE_MOUNT" "$DRIVE_MOUNT_ROOT" "$TMP_DIR" "$DROP_MOUNT"
rm -f "$INJECT_LOCK" "$INJECT_LOCK.completed" "${DROP_INJECT_LOCK:-}" "$TMP_DIR/clip_file_config" 2>/dev/null || true
rm -rf "$CLIP_LOCK" "$CLIP_LOCK".reaping.* 2>/dev/null || true

CAFFEINATE_PID=""
TEXT_INPUT_PID=""
DROP_EVENTS_PID=""
CLIPBOARD_PID=""
WINDOW_REPORTER_PID=""
window_report_generation=""
SCROLL_RELAY_PID=""
scroll_relay_generation=""
# Ask for Accessibility at most once per agent run.
scroll_relay_prompted=""
FILE_SYNC_PID=""
FILE_SYNC_DONE="$TMP_DIR/file-sync.done"
__REIMS_TIMEZONE_AGENT__

stop_window_reporter() {
    if [ -n "${WINDOW_REPORTER_PID:-}" ]; then
        kill "$WINDOW_REPORTER_PID" 2>/dev/null || true
        wait "$WINDOW_REPORTER_PID" 2>/dev/null || true
    fi
    WINDOW_REPORTER_PID=""
    window_report_generation=""
}

stop_scroll_relay() {
    if [ -n "${SCROLL_RELAY_PID:-}" ]; then
        pkill -P "$SCROLL_RELAY_PID" 2>/dev/null || true
        kill "$SCROLL_RELAY_PID" 2>/dev/null || true
        wait "$SCROLL_RELAY_PID" 2>/dev/null || true
    fi
    SCROLL_RELAY_PID=""
    scroll_relay_generation=""
}

# Key remaps the host asks for ("src:dst,..." in decimal HID usages), merged
# into hidutil's UserKeyMapping: entries this agent set before, or whose
# source the request now maps, are replaced; the user's own are kept.
# hidutil's mapping lasts until logout, so the agent takes its entries back
# when it exits.
key_remap_owned=""
key_remap_applied=""
key_remap_synced=""

apply_key_remap() {
    current=$(/usr/bin/hidutil property --get UserKeyMapping 2>/dev/null) || return 1
    plan=$(printf '%s\n' "$current" | LC_ALL=C awk -v owned="$key_remap_owned" -v want="$1" '
        function number(value,    i, n, digit) {
            if (value ~ /^[0-9]+$/) return value + 0
            if (value !~ /^0[xX][0-9a-fA-F]+$/) { invalid = 1; return 0 }
            for (i = 3; i <= length(value); i++) {
                digit = index("0123456789abcdef", tolower(substr(value, i, 1))) - 1
                n = 16 * n + digit
            }
            return n
        }
        function append(src, dst) {
            if (entries != "") entries = entries ","
            entries = entries sprintf("{\"HIDKeyboardModifierMappingSrc\":%.0f,\"HIDKeyboardModifierMappingDst\":%.0f}", src, dst)
        }
        BEGIN {
            RS = "}"
            n = split(owned, o, ",")
            for (i = 1; i <= n; i++) if (o[i] != "") drop[o[i]] = 1
            n = split(want, w, ",")
            for (i = 1; i <= n; i++) {
                if (split(w[i], p, ":") != 2) continue
                drop[p[1]] = 1
                wants[++nw] = w[i]
            }
        }
        {
            n = split($0, fields, /[[:space:]=;{}(),]+/)
            have_src = have_dst = 0
            for (i = 1; i <= n; i++) {
                if (fields[i] == "HIDKeyboardModifierMappingSrc") {
                    src = number(fields[++i])
                    have_src++
                } else if (fields[i] == "HIDKeyboardModifierMappingDst") {
                    dst = number(fields[++i])
                    have_dst++
                } else if (fields[i] != "" && fields[i] != "null" && fields[i] != "UserKeyMapping") {
                    invalid = 1
                }
            }
            if (!have_src && !have_dst) next
            if (have_src != 1 || have_dst != 1) { invalid = 1; next }
            if (!(sprintf("%.0f", src) in drop)) append(src, dst)
        }
        END {
            if (invalid) exit 1
            for (i = 1; i <= nw; i++) {
                split(wants[i], p, ":")
                append(p[1], p[2])
            }
            printf "{\"UserKeyMapping\":[%s]}\n", entries
        }
    ') || return 1
    /usr/bin/hidutil property --set "$plan" >/dev/null 2>&1 || return 1
    key_remap_owned=$(printf '%s\n' "$1" | tr ',' '\n' | sed -n 's/^\([0-9][0-9]*\):[0-9][0-9]*$/\1/p' | tr '\n' ',')
    key_remap_applied="$1"
}

sync_key_remap() {
    case "$1" in
        *'"key_remap"'*) ;;
        *) return 0 ;;
    esac
    wanted_remap=$(printf '%s\n' "$1" | sed -n 's/.*"key_remap"[[:space:]]*:[[:space:]]*"\([0-9:,]*\)".*/\1/p')
    if [ -n "$key_remap_synced" ] && [ "$wanted_remap" = "$key_remap_applied" ]; then
        return 0
    fi
    if [ -z "$wanted_remap" ] && [ -z "$key_remap_owned" ]; then
        key_remap_applied=""
        key_remap_synced=1
        return 0
    fi
    apply_key_remap "$wanted_remap" && key_remap_synced=1
}

clear_key_remap() {
    [ -n "$key_remap_owned" ] || return 0
    apply_key_remap "" || true
}

cleanup() {
    if [ -n "${FILE_SYNC_PID:-}" ]; then
        if [ ! -f "$FILE_SYNC_DONE" ]; then
            pkill -P "$FILE_SYNC_PID" 2>/dev/null || true
            kill "$FILE_SYNC_PID" 2>/dev/null || true
        fi
        wait "$FILE_SYNC_PID" 2>/dev/null || true
    fi
    if [ -n "$CAFFEINATE_PID" ]; then
        kill "$CAFFEINATE_PID" 2>/dev/null || true
    fi
    if [ -n "${DROP_EVENTS_PID:-}" ]; then
        kill "$DROP_EVENTS_PID" 2>/dev/null || true
    fi
    if [ -n "$TEXT_INPUT_PID" ]; then
        kill "$TEXT_INPUT_PID" 2>/dev/null || true
    fi
    if [ -n "$CLIPBOARD_PID" ]; then
        kill "$CLIPBOARD_PID" 2>/dev/null || true
    fi
    stop_window_reporter
    stop_scroll_relay
    clear_key_remap
    if [ -n "${SHARE_PROBE_PID:-}" ]; then
        kill "$SHARE_PROBE_PID" 2>/dev/null || true
    fi
    rm -f "$INJECT_LOCK" "$INJECT_LOCK.completed" "${DROP_INJECT_LOCK:-}" \
        ${FILE_SYNC_DONE:+"$FILE_SYNC_DONE"} ${TMP_DIR:+"$TMP_DIR/sync-download.part"} 2>/dev/null || true
}
trap cleanup EXIT
trap 'exit 0' INT TERM

__REIMS_IDENTITY_HELPERS__

load_conf() {
    if [ -f "/Volumes/REIMSTOOLS/config" ] &&
        { [ ! -f "$CONF" ] || same_guest_identity "$CONF" "/Volumes/REIMSTOOLS/config"; }; then
        if conf_tmp=$(mktemp "$TMP_DIR/config.XXXXXX"); then
            if ! cp "/Volumes/REIMSTOOLS/config" "$conf_tmp" || ! mv -f "$conf_tmp" "$CONF"; then
                rm -f "$conf_tmp"
            fi
        fi
    fi
    if [ -f "$CONF" ]; then
        # shellcheck disable=SC1090
        . "$CONF"
    fi
}

REIMS_HOST_URL=""
REIMS_HOST_PORT=""
REIMS_TOKEN=""
REIMS_VM=""
load_conf

__REIMS_URLENCODE__

hash_file() {
    shasum -a 256 "$1" 2>/dev/null | awk '{print $1}'
}

hash_png_file() {
    # Matches server payloadHash(ClipPNG): sha256("png:" + bytes)
    { printf 'png:'; cat "$1"; } | shasum -a 256 2>/dev/null | awk '{print $1}'
}

hash_files_file() {
    { printf 'files:'; cat "$1"; } | shasum -a 256 2>/dev/null | awk '{print $1}'
}
