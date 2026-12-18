// SPDX-License-Identifier: GPL-2.0-or-later

// Package launch starts the application of a resolved window
// (specs/restore FR-302, FR-307): D-Bus activation, Exec= and terminal
// command lines, and Nautilus folders.
//
// A command line is started as preppyd's child and then moved to its own
// transient systemd scope, app-preppy-<AppID>-<pid>.scope (the naming
// gnome-shell uses for app-gnome-…), so the application does not live in
// preppyd's unit and survives a preppyd restart (user decision 2026-12-15).
package launch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/resolve"
)

// Launcher starts one resolved window's application. A non-nil error means
// it was not started (FR-307 launch_failed; the error text is the detail).
// warning is set when it was started but something around it failed.
type Launcher interface {
	Launch(ctx context.Context, l resolve.Launch) (warning string, err error)
}

// Bus names, paths and methods used.
const (
	systemdName                     = "org.freedesktop.systemd1"
	systemdPath     dbus.ObjectPath = "/org/freedesktop/systemd1"
	startTransient                  = "org.freedesktop.systemd1.Manager.StartTransientUnit"
	activate                        = "org.freedesktop.Application.Activate"
	activateAction                  = "org.freedesktop.Application.ActivateAction"
	open                            = "org.freedesktop.Application.Open"
	fileManagerName                 = "org.freedesktop.FileManager1"
	fileManagerPath dbus.ObjectPath = "/org/freedesktop/FileManager1"
	showFolders                     = fileManagerName + ".ShowFolders"
	gtkOpen                         = "org.gtk.Application.Open"
	// newWindowHint makes Nautilus open each URI of gtkOpen in a new window,
	// also when the folder is already open (Spike 07). ShowFolders alone
	// adds tabs to an open window.
	newWindowHint = "new-window"
)

// StartFunc starts argv in dir with env, stdin and output on /dev/null, in a
// new session, and returns its pid. It does not wait for the program.
type StartFunc func(argv []string, dir string, env []string) (pid uint32, err error)

// Starter is the Launcher of preppyd.
type Starter struct {
	// Caller is the session bus: applications, FileManager1 and the user's
	// systemd manager.
	Caller bus.Caller
	// Env is the session environment given to started programs (preppyd's
	// own, os.Environ()); variables of preppyd's own unit are dropped.
	Env []string
	// Start starts a program; New sets StartProcess.
	Start StartFunc
}

var _ Launcher = (*Starter)(nil)

// New returns a Starter over c with env, starting programs with
// StartProcess.
func New(c bus.Caller, env []string) *Starter {
	return &Starter{Caller: c, Env: env, Start: StartProcess}
}

// Launch implements Launcher.
func (s *Starter) Launch(ctx context.Context, l resolve.Launch) (string, error) {
	switch l.Method {
	case resolve.MethodDBus:
		// platform_data is empty: no startup notification token.
		var err error
		if len(l.URIs) > 0 {
			// open-documents FR-502: the documents instead of Activate;
			// they win over an action (the plan gives none with documents).
			_, err = s.Caller.Call(ctx, l.BusName, dbus.ObjectPath(l.ObjectPath), open, 0,
				l.URIs, map[string]dbus.Variant{})
			if err != nil {
				return "", fmt.Errorf("D-Bus Open failed: %s", callError(err))
			}
			return "", nil
		}
		if l.Action != "" {
			_, err = s.Caller.Call(ctx, l.BusName, dbus.ObjectPath(l.ObjectPath), activateAction, 0,
				l.Action, []dbus.Variant{}, map[string]dbus.Variant{})
		} else {
			_, err = s.Caller.Call(ctx, l.BusName, dbus.ObjectPath(l.ObjectPath), activate, 0, map[string]dbus.Variant{})
		}
		if err != nil {
			return "", fmt.Errorf("D-Bus activation failed: %s", callError(err))
		}
		return "", nil
	case resolve.MethodNautilus:
		// restore FR-302a: the first location in a new window, then the
		// other tabs; ShowFolders adds them to the window opened last.
		if len(l.Locations) == 0 {
			return "", errors.New("no Files location")
		}
		_, err := s.Caller.Call(ctx, l.BusName, dbus.ObjectPath(l.ObjectPath), gtkOpen, 0,
			l.Locations[:1], newWindowHint, map[string]dbus.Variant{})
		if err != nil {
			return "", fmt.Errorf("could not open Files: %s", callError(err))
		}
		if len(l.Locations) > 1 {
			_, err = s.Caller.Call(ctx, fileManagerName, fileManagerPath, showFolders, 0, l.Locations[1:], "")
			if err != nil {
				return fmt.Sprintf("Files tabs not opened: %s", callError(err)), nil
			}
		}
		return "", nil
	case resolve.MethodExec, resolve.MethodTerminal:
		if len(l.Argv) == 0 {
			return "", errors.New("command line is empty")
		}
		pid, err := s.Start(l.Argv, l.Dir, SessionEnv(s.Env))
		if err != nil {
			return "", fmt.Errorf("launch failed: %v", err)
		}
		if err := s.scope(ctx, l.DesktopID, pid); err != nil {
			return fmt.Sprintf("could not move the application to its own systemd unit (%s); it may close if preppyd restarts", callError(err)), nil
		}
		return "", nil
	case resolve.MethodNone:
		return "", errors.New("no launch method: " + l.Reason)
	}
	return "", fmt.Errorf("unknown launch method %q", l.Method)
}

// scope moves pid into a new transient scope unit.
func (s *Starter) scope(ctx context.Context, desktopID string, pid uint32) error {
	type prop struct {
		Name  string
		Value dbus.Variant
	}
	type aux struct {
		Name  string
		Props []prop
	}
	props := []prop{
		{"Description", dbus.MakeVariant("Application launched by preppy")},
		{"PIDs", dbus.MakeVariant([]uint32{pid})},
		{"CollectMode", dbus.MakeVariant("inactive-or-failed")},
	}
	_, err := s.Caller.Call(ctx, systemdName, systemdPath, startTransient, 0,
		ScopeName(desktopID, pid), "fail", props, []aux{})
	return err
}

// ScopeName is app-preppy-<id>-<pid>.scope, id being the desktop id without
// ".desktop", escaped as systemd-escape does (XDG application unit names).
func ScopeName(desktopID string, pid uint32) string {
	return fmt.Sprintf("app-preppy-%s-%d.scope", escape(strings.TrimSuffix(desktopID, ".desktop")), pid)
}

// escape is systemd-escape of a unit name part: ASCII letters, digits, ':',
// '_' and '.' (not first) are kept, everything else is \xNN.
func escape(s string) string {
	if s == "" {
		return "unknown"
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == ':' || c == '_' || c == '.' && i > 0
		if ok {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, `\x%02x`, c)
		}
	}
	return b.String()
}

// unitVars are set by systemd for preppyd's own unit; a started application
// must not inherit them (NOTIFY_SOCKET would let it talk for preppyd).
var unitVars = map[string]bool{
	"INVOCATION_ID":    true,
	"JOURNAL_STREAM":   true,
	"NOTIFY_SOCKET":    true,
	"MANAGERPID":       true,
	"MAINPID":          true,
	"LISTEN_PID":       true,
	"LISTEN_FDS":       true,
	"LISTEN_FDNAMES":   true,
	"WATCHDOG_PID":     true,
	"WATCHDOG_USEC":    true,
	"SYSTEMD_EXEC_PID": true,
}

// SessionEnv is env without the variables of preppyd's own unit.
func SessionEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if !unitVars[k] {
			out = append(out, kv)
		}
	}
	return out
}

func callError(err error) string {
	var e dbus.Error
	if errors.As(err, &e) {
		return strings.TrimSpace(e.Name + ": " + fmt.Sprint(e.Body...))
	}
	return err.Error()
}

// StartProcess is the StartFunc of preppyd: argv[0] is looked up in env's
// PATH, the program runs in its own session with no terminal and its
// output discarded; it is reaped in the background.
func StartProcess(argv []string, dir string, env []string) (uint32, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	if p, ok := lookEnv(env, "PATH"); ok && !strings.Contains(argv[0], "/") {
		path, err := lookPath(argv[0], p)
		if err != nil {
			return 0, err
		}
		cmd.Path = path
	}
	cmd.Dir = dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	go cmd.Wait()
	return uint32(cmd.Process.Pid), nil
}

func lookEnv(env []string, key string) (string, bool) {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v, true
		}
	}
	return "", false
}

// lookPath finds an executable file named name in the directories of
// pathList (the session's PATH, which may differ from preppyd's).
func lookPath(name, pathList string) (string, error) {
	for _, dir := range filepath.SplitList(pathList) {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s: not found in PATH", name)
}
