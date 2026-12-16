# SPDX-License-Identifier: GPL-2.0-or-later
# Helpers for nested-test scenarios. Source it: . "$(dirname "$0")/lib.sh"

TESTS_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
CALLER_JS=$TESTS_DIR/caller.js

# make_caller <path>: copy gjs-console to <path>, so a process started from it has
# /proc/<pid>/exe = <path>. Run it as: <path> -m "$CALLER_JS" [options] <dest> ...
make_caller() {
    mkdir -p "$(dirname "$1")"
    cp /usr/bin/gjs-console "$1"
}

# --- GetWindows reply check (T-034, T-035 scenarios)
REPLY_JS='
const {GLib} = imports.gi;
const out = JSON.parse(ARGV[0]);
if (out.error !== undefined || out.reply === undefined) {
    print(`error ${out.error}: ${out.message}`);
} else {
    const v = GLib.Variant.parse(null, out.reply, null, null);
    const t = v.get_type_string();
    if (t !== "((ut)aa{sv})") {
        print(`type ${t}`);
    } else {
        const [pid, start] = v.get_child_value(0).recursiveUnpack();
        print(`ok ${t} ${pid} ${start}`);
    }
}'
# expect_reply <name> <caller.js output>: the caller got a valid GetWindows reply: no error,
# type ((ut)aa{sv}), shell pid and starttime both non-zero. The reply's GVariant text
# (caller.js prints it with type annotations) is parsed back with gjs to read its type and
# the shell identity. Reports with the scenario's own ok/fail functions.
expect_reply() {
    echo "$1: $2"
    local got
    got=$(gjs -c "$REPLY_JS" "$2" 2>&1)
    case $got in
        "ok (("*) set -- "$1" $got
                  if [ "$4" != 0 ] && [ "$5" != 0 ]; then ok "$1: $3, shell $4 $5"
                  else fail "$1: shell identity is empty ($4 $5)"; fi ;;
        *) fail "$1: want a GetWindows reply ((ut)aa{sv}), got: $got" ;;
    esac
}

# --- Helpers for the T-041 integration scenarios (tests/integration-*.sh), run by
# tools/integration-test.sh through tools/nested-test.sh. Lines are "integration OK: ...",
# "integration FAIL: ..." and the machine-read "integration RUNTIME|CODE ..." lines.
INTEG_FAILED=0
integ_ok()   { echo "integration OK:   $*"; }
integ_fail() { echo "integration FAIL: $*"; INTEG_FAILED=1; }
integ_check() { if eval "$1"; then integ_ok "$2"; else integ_fail "$2"; fi; }

# integ_shell_pid: pid of org.gnome.Shell on the (nested) session bus, or "".
integ_shell_pid() {
    timeout 10 gdbus call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus \
        --method org.freedesktop.DBus.GetConnectionUnixProcessID org.gnome.Shell |
        sed -n 's/^(uint32 \([0-9]*\),)$/\1/p'
}

# integ_starttime <pid>: field 22 of /proc/<pid>/stat (comm may contain spaces: cut at ") ").
integ_starttime() { sed 's/^.*) //' "/proc/$1/stat" | awk '{print $20}'; }

# integ_common <tag>: checks every run makes, then sets SHELL_PID and DEV (the preppyd
# copy at the shell's PREPPY_DEV_DAEMON path).
#   - the session bus is the nested one, not the main session's /run/user/<uid>/bus;
#   - XDG_RUNTIME_DIR is ~/preppy-nested/runtime (for us and for the nested shell), not
#     /run/user/<uid>, and is fresh: no marker of an earlier run in it;
#   - GetExtensionInfo(uuid).path starts with $HOME/preppy-nested/data/.
integ_common() {
    INTEG_TAG=$1
    case ${DBUS_SESSION_BUS_ADDRESS:-} in
        ''|*/run/user/*) integ_fail "session bus is not the nested one: '${DBUS_SESSION_BUS_ADDRESS:-}'"; return 1 ;;
    esac
    integ_ok "nested session bus: $DBUS_SESSION_BUS_ADDRESS"

    SHELL_PID=$(integ_shell_pid)
    [ -n "$SHELL_PID" ] || { integ_fail "no pid for org.gnome.Shell"; return 1; }

    local rt=$HOME/preppy-nested/runtime shell_rt
    shell_rt=$(tr '\0' '\n' <"/proc/$SHELL_PID/environ" | sed -n 's/^XDG_RUNTIME_DIR=//p')
    integ_check '[ "$XDG_RUNTIME_DIR" = "$rt" ] && [ "$shell_rt" = "$rt" ]' \
        "XDG_RUNTIME_DIR=$XDG_RUNTIME_DIR (shell: $shell_rt), not /run/user/$(id -u)"
    local markers
    markers=$(ls -A "$XDG_RUNTIME_DIR" | grep '^preppy-integration-')
    integ_check '[ -z "$markers" ]' "XDG_RUNTIME_DIR is fresh (no earlier run marker${markers:+: $markers})"
    : >"$XDG_RUNTIME_DIR/preppy-integration-$INTEG_TAG"
    echo "integration RUNTIME $INTEG_TAG $(stat -c '%i %W' "$XDG_RUNTIME_DIR")"

    local info path
    info=$(timeout 10 gdbus call --session --dest org.gnome.Shell --object-path /org/gnome/Shell \
        --method org.gnome.Shell.Extensions.GetExtensionInfo "$UUID")
    path=$(sed -n "s/.*'path': <'\([^']*\)'>.*/\1/p" <<<"$info")
    case $path in
        "$HOME/preppy-nested/data/"*) integ_ok "GetExtensionInfo path=$path" ;;
        *) integ_fail "GetExtensionInfo path='$path' is not under $HOME/preppy-nested/data/ (reply: $info)" ;;
    esac

    DEV=$(tr '\0' '\n' <"/proc/$SHELL_PID/environ" | sed -n 's/^PREPPY_DEV_DAEMON=//p')
    [ -n "$DEV" ] && [ -x "$DEV" ] || {
        integ_fail "no preppyd at the shell's PREPPY_DEV_DAEMON='$DEV'"; return 1; }
    integ_ok "preppyd: $DEV ($("$DEV" --version))"
}

# integ_run_check <code-tag>: runs "$DEV --check-extension" once on the nested bus; sets
# CHECK_OUT and CHECK_RC and prints "integration CODE <code-tag> <rc>".
integ_run_check() {
    CHECK_OUT=$(timeout 60 "$DEV" --check-extension 2>&1)
    CHECK_RC=$?
    echo "--- preppyd --check-extension ($1)"
    echo "$CHECK_OUT"
    echo "integration CODE $1 $CHECK_RC"
}

# integ_field <name>: value of the "<name>: ..." line of CHECK_OUT.
integ_field() { sed -n "s/^$1: //p" <<<"$CHECK_OUT" | head -1; }
