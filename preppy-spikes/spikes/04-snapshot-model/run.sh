#!/bin/bash
# Spike 04: two-snapshot model, nested headless shell. A single foreground run; when it finishes, no process is left behind.
# Usage: bash run.sh <discover|main>
# Isolation: same as 03a/03b (dbus-run-session + GSETTINGS_BACKEND=memory + XDG_DATA_HOME); the main session is not touched.
set -u
SCEN=${1:?discover|main}
UUID=preppy-snap@local
BASE=$HOME/spikes/04-snapshot-model
export XDG_DATA_HOME=$BASE/nested-data
export XDG_RUNTIME_DIR=/run/user/$(id -u)
export GSETTINGS_BACKEND=memory
export XDG_CURRENT_DESKTOP=GNOME
export GDK_BACKEND=wayland
unset DISPLAY WAYLAND_DISPLAY
rm -rf "$XDG_DATA_HOME"; mkdir -p "$XDG_DATA_HOME/gnome-shell/extensions" "$BASE/raw"
cp -r "$BASE/$UUID" "$BASE/preppy-closer@local" "$XDG_DATA_HOME/gnome-shell/extensions/"
STAMP=$(date +%H%M%S)
export LOG=$BASE/raw/$SCEN-$STAMP.shell.log      # gnome-shell output (includes the snapshot lines)
export STEPS=$BASE/raw/$SCEN-$STAMP.steps.log    # step times
export SCEN UUID BASE STAMP

dbus-run-session -- bash -c '
  ts() { date +%H:%M:%S.%3N; }
  step() { echo "$(ts) $*" | tee -a "$STEPS"; }
  PIDS=()
  launch() {  # launch <name> <cmd...>
    local name=$1; shift
    step "ACTION $name: $*"
    # no job control: the background child is not a group leader, so setsid execs directly and $! is the app pid
    setsid "$@" >"$BASE/raw/$SCEN-$STAMP.app-$name.out" 2>&1 </dev/null &
    local p=$!
    PIDS+=("$p"); step "  pid=$p"; LASTPID=$p
    sleep 3
  }
  nsnap() { grep -c "\"ev\":\"snapshot\"" "$LOG"; }
  snapshot() {  # snapshot <label>: disable + enable, wait for the new line
    local before; before=$(nsnap)
    step "SNAPSHOT $1 (disable+enable)"
    timeout 5 gnome-extensions disable "$UUID" 2>&1 | tee -a "$STEPS"
    timeout 5 gnome-extensions enable "$UUID" 2>&1 | tee -a "$STEPS"
    for i in $(seq 1 50); do [ "$(nsnap)" -gt "$before" ] && break; sleep 0.1; done
    step "  snapshot lines: $before -> $(nsnap)"
  }
  gnome-shell --wayland --no-x11 --headless --virtual-monitor 1280x800 >>"$LOG" 2>&1 &
  SP=$!
  step "start gnome-shell pid=$SP"
  if ! gdbus wait --session --timeout 60 org.gnome.Shell; then step "org.gnome.Shell did not appear"; kill -9 $SP; exit 1; fi
  for i in $(seq 1 100); do timeout 3 gnome-extensions list 2>/dev/null | grep -qx "$UUID" && break; sleep 0.1; done
  export WAYLAND_DISPLAY=$(sed -n "s/.*Using Wayland display name .\(wayland-[0-9]*\).*/\1/p" "$LOG" | head -1)
  step "shell ready wayland=$WAYLAND_DISPLAY ext=$(timeout 3 gnome-extensions info $UUID | sed -n "s/.*State: //p")"

  case $SCEN in
  discover)
    launch te1 gnome-text-editor
    launch te2 gnome-text-editor --new-window
    step "INTROSPECT /org/gnome/TextEditor"
    gdbus introspect --session --dest org.gnome.TextEditor --object-path /org/gnome/TextEditor --recurse --only-properties 2>&1 | grep -E "^ *node|interface" | tee -a "$STEPS"
    step "org.gtk.Actions.List /org/gnome/TextEditor (app)"
    timeout 3 gdbus call --session --dest org.gnome.TextEditor --object-path /org/gnome/TextEditor --method org.gtk.Actions.List 2>&1 | tee -a "$STEPS"
    for w in 1 2 3; do
      step "org.gtk.Actions.List /org/gnome/TextEditor/window/$w"
      timeout 3 gdbus call --session --dest org.gnome.TextEditor --object-path /org/gnome/TextEditor/window/$w --method org.gtk.Actions.List 2>&1 | tee -a "$STEPS"
    done
    snapshot discover
    ;;
  main)
    launch calc1 gnome-calculator; CALC1=$LASTPID
    # START / STOP mark the start and stop snapshots of the recording.
    snapshot START
    launch te1 gnome-text-editor; TE=$LASTPID
    snapshot after-te1
    step "ACTION close calc1: kill -TERM $CALC1"; kill -TERM "$CALC1"; sleep 3
    snapshot after-close-calc1
    launch te2 gnome-text-editor --new-window
    snapshot after-te2
    launch calc2 gnome-calculator
    snapshot after-calc2
    step "ACTION close te window: enable+disable preppy-closer@local (lowest-seq Text Editor window, Meta.Window.delete)"
    timeout 5 gnome-extensions enable preppy-closer@local 2>&1 | tee -a "$STEPS"; sleep 3
    timeout 5 gnome-extensions disable preppy-closer@local 2>&1 | tee -a "$STEPS"
    snapshot after-close-te
    launch te3 gnome-text-editor --new-window
    snapshot STOP
    ;;
  esac

  step "cleanup: disable, kill app pids ${PIDS[*]}"
  timeout 5 gnome-extensions disable "$UUID" >/dev/null 2>&1
  step "app pids alive before kill: $(for p in "${PIDS[@]}"; do kill -0 $p 2>/dev/null && echo -n "$p "; done)"
  for p in "${PIDS[@]}"; do kill "$p" 2>/dev/null; done; sleep 1
  kill $SP 2>/dev/null; for i in $(seq 1 20); do kill -0 $SP 2>/dev/null || break; sleep 0.25; done; kill -9 $SP 2>/dev/null; wait $SP
  step "shell exit=$?"
'
rm -rf "$XDG_DATA_HOME"
echo "steps=$STEPS log=$LOG"
