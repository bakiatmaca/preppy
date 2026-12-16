# Run on the VM via: ssh preppy-vm 'bash -s' -- <name> <pgrep-regex> < scenario.sh
# Starts launchwatch, waits for ~/spikes/02-launch-paths/stop-<name>,
# then prints journal "Started" lines and the final state of matching processes.
name=$1; pat=$2
cd ~/spikes/02-launch-paths || exit 1
show() {
  for p in $(pgrep -u "$(id -u)" -f "$pat"); do
    [ "$p" = "$$" ] && continue  # skip this script's own bash
    ps -o pid=,ppid=,lstart=,args= -p "$p"
    echo "    cgroup: $(cat /proc/$p/cgroup 2>/dev/null)"
    printf '    env:   '
    tr '\0' '\n' < /proc/$p/environ 2>/dev/null \
      | grep -E '^(GIO_LAUNCHED_DESKTOP_FILE|GIO_LAUNCHED_DESKTOP_FILE_PID|XDG_ACTIVATION_TOKEN|DESKTOP_STARTUP_ID)=' | tr '\n' ' '
    echo
  done
}
echo "### $name pattern=$pat"
echo "--- processes matching before:"; show
start=$(date '+%Y-%m-%d %H:%M:%S'); echo "--- start $start"
rm -f "stop-$name"
timeout 900 ./launchwatch -d 840s -stop "stop-$name"; echo "launchwatch exit=$?"
end=$(date '+%Y-%m-%d %H:%M:%S'); echo "--- end $end"
echo "--- journalctl --user Started:"
journalctl --user --since "$start" --until "$end" --no-pager -o short-precise | grep -E 'Started '
echo "--- processes matching after:"; show
pgrep -a launchwatch || echo "no launchwatch left"
