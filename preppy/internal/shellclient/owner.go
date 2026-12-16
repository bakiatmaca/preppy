// SPDX-License-Identifier: GPL-2.0-or-later

package shellclient

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"
)

// ShellExe is the gnome-shell binary that must own org.gnome.Shell.
const ShellExe = "/usr/bin/gnome-shell"

// procFS is what the owner check reads from /proc; tests replace it.
type procFS interface {
	Readlink(name string) (string, error)
	ReadFile(name string) ([]byte, error)
}

type osProc struct{}

func (osProc) Readlink(name string) (string, error) { return os.Readlink(name) }
func (osProc) ReadFile(name string) ([]byte, error) { return os.ReadFile(name) }

// ownerCheck verifies that the owner of org.gnome.Shell is gnome-shell
// before the daemon sends it placements or trusts its window list
// (security audit F-03). gnome-shell owns the name with ALLOW_REPLACEMENT,
// so another process of the user could take it over.
//
// The owner passes when its process runs ShellExe (or ShellExe after a
// package update replaced the file), in the daemon's own mount namespace
// (so the path means the same file: a bind mount in a private namespace or
// a container does not pass), and is not stopped (a process stopped right
// after exec of ShellExe does not pass). Like the extension's check this is
// not a boundary against all code of the same user; it makes the takeover
// hard and visible.
type ownerCheck struct {
	proc procFS
	mu   sync.Mutex
	// ok holds unique names that passed; a unique name is never reused on
	// a bus, and the process behind it cannot change (only exec).
	ok map[string]bool
}

func (o *ownerCheck) verify(pid uint32) error {
	p := "/proc/" + strconv.FormatUint(uint64(pid), 10)
	exe, err := o.proc.Readlink(p + "/exe")
	if err != nil {
		return fmt.Errorf("read exe of pid %d: %w", pid, err)
	}
	if exe != ShellExe && exe != ShellExe+" (deleted)" {
		return fmt.Errorf("pid %d runs %q, not %s", pid, exe, ShellExe)
	}
	theirs, err1 := o.proc.Readlink(p + "/ns/mnt")
	ours, err2 := o.proc.Readlink("/proc/self/ns/mnt")
	if err1 != nil || err2 != nil || theirs != ours {
		return fmt.Errorf("pid %d is in another mount namespace", pid)
	}
	stat, err := o.proc.ReadFile(p + "/stat")
	if err != nil {
		return fmt.Errorf("read stat of pid %d: %w", pid, err)
	}
	// The state is the field after the ")" that ends comm.
	i := strings.LastIndexByte(string(stat), ')')
	if i < 0 || i+2 >= len(stat) {
		return fmt.Errorf("pid %d: malformed stat", pid)
	}
	if s := stat[i+2]; s == 'T' || s == 't' {
		return fmt.Errorf("pid %d is stopped", pid)
	}
	return nil
}

// owner returns the unique name of the verified owner of org.gnome.Shell.
// A missing owner is the bus daemon's NameHasNoOwner error, so it is still
// classified as "shell not running"; a failed check is an
// org.freedesktop.DBus.Error.Failed error (ExtensionFailed).
func (o *ownerCheck) owner(ctx context.Context, conn *dbus.Conn) (string, error) {
	var name string
	if err := conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, ShellBusName).Store(&name); err != nil {
		return "", err
	}
	o.mu.Lock()
	known := o.ok[name]
	o.mu.Unlock()
	if known {
		return name, nil
	}
	var pid uint32
	if err := conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixProcessID", 0, name).Store(&pid); err != nil {
		return "", err
	}
	if err := o.verify(pid); err != nil {
		return "", &dbus.Error{Name: ErrNameCallFailed, Body: []any{"preppyd: " + ShellBusName + " is not owned by gnome-shell: " + err.Error()}}
	}
	o.mu.Lock()
	if o.ok == nil {
		o.ok = map[string]bool{}
	}
	o.ok[name] = true
	o.mu.Unlock()
	return name, nil
}
