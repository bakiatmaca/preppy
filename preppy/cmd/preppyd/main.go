// SPDX-License-Identifier: GPL-2.0-or-later

// Command preppyd is the preppy daemon, run as a systemd user service.
//
//	preppyd             serve on the session bus
//	preppyd --version   print the version and exit
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/autostart"
	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/daemon"
	"github.com/bakiatmaca/preppy/preppy/internal/display"
	"github.com/bakiatmaca/preppy/preppy/internal/filemanager"
	"github.com/bakiatmaca/preppy/preppy/internal/launch"
	"github.com/bakiatmaca/preppy/preppy/internal/procctx"
	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/resolve"
	"github.com/bakiatmaca/preppy/preppy/internal/service"
	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
	"github.com/bakiatmaca/preppy/preppy/internal/version"
)

// devFlags holds development-only flags (e.g. --check-extension) that files
// built with the devtools tag add in init(). It is empty in the shipped
// binary. Each function runs the flag and returns the exit code.
var devFlags = map[string]func() int{}

func main() {
	var err error
	switch {
	case len(os.Args) == 2 && devFlags[os.Args[1]] != nil:
		os.Exit(devFlags[os.Args[1]]())
	case len(os.Args) == 2 && os.Args[1] == "--version":
		err = run(os.Stdout)
	case len(os.Args) == 1:
		err = serve()
	default:
		fmt.Fprintln(os.Stderr, "usage: preppyd [--version]")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "preppyd:", err)
		os.Exit(1)
	}
}

func run(w io.Writer) error {
	_, err := fmt.Fprintf(w, "preppyd %s\n", version.Version)
	return err
}

// serve takes the daemon's bus name and publishes its interface until it is
// stopped (SIGTERM, SIGINT) or the bus connection closes. If the name cannot
// be taken it returns an error and the daemon exits.
func serve() error {
	conn, err := bus.ConnectSession()
	if err != nil {
		return err
	}
	defer conn.Close()
	// The recorder and the restorer both change profile files.
	files := &sync.Mutex{}
	// No plan while a recording is open (specs/autostart-profile FR-1113);
	// rec is set before the interface is published.
	var rec *daemon.Recorder
	res := newRestorer(conn, files, func() bool { return rec.Open() })
	rec = newRecorder(conn, files, res.Exclusive)
	if err := service.Start(conn, rec, res); err != nil {
		return err
	}
	checkAutostartGUI(files, os.Getenv, exec.LookPath, os.Stderr)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	select {
	case <-sig:
		return nil
	case <-conn.Context().Done():
		return fmt.Errorf("session bus connection closed")
	}
}

// newRecorder wires the recording state machine to the real world: the
// extension over conn, /proc, /dev, Mutter DisplayConfig, Nautilus and the
// user's config directory (specs/record T-208).
func newRecorder(conn *dbus.Conn, files sync.Locker, exclusive func() (func(), bool)) *daemon.Recorder {
	caller := bus.ConnCaller{Conn: conn}
	return daemon.NewRecorder(daemon.New(shellclient.New(conn), selfExe()), daemon.RecorderDeps{
		Proc: procctx.OS(),
		Dev:  os.DirFS("/dev"),
		Monitors: func(ctx context.Context) ([]record.Monitor, string) {
			return display.Monitors(ctx, caller)
		},
		Locations: func(ctx context.Context) (map[string][]string, string) {
			return filemanager.Locations(ctx, caller)
		},
		Getenv:    os.Getenv,
		Now:       time.Now,
		Write:     record.Write,
		SerialKey: machineID(),
		Files:     files,
		Exclusive: exclusive,
	})
}

// machineID is the key of the monitor serial hash (record.HashSerial): the
// contents of /etc/machine-id, or an empty key if it cannot be read (the
// serial is still not stored in clear).
func machineID() []byte {
	b, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		return nil
	}
	return bytes.TrimSpace(b)
}

// selfExe is the daemon's /proc/self/exe, shown when the extension rejects
// the daemon (FR-109 c).
func selfExe() string {
	p, err := os.Readlink("/proc/self/exe")
	if err != nil {
		return "?"
	}
	return p
}

// newRestorer wires the restore (specs/restore T-310): the extension over
// conn, the .desktop files under /, DisplayConfig, and launching in the
// session environment preppyd was started with (the systemd user manager's).
func newRestorer(conn *dbus.Conn, files sync.Locker, recordingOpen func() bool) *daemon.Restorer {
	caller := bus.ConnCaller{Conn: conn}
	shell := shellclient.New(conn)
	env := resolve.Env{
		Getenv: os.Getenv,
		Root:   os.DirFS("/"),
		LookPath: func(p string) bool {
			_, err := exec.LookPath(p)
			return err == nil
		},
		ContainerExists: containerExists,
	}
	return daemon.NewRestorer(daemon.New(shell, selfExe()), shell, daemon.RestorerDeps{
		Getenv:   os.Getenv,
		ReadFile: record.ReadFile,
		Resolve:  func(ws []record.Window) []resolve.Launch { return resolve.ResolveAll(ws, env) },
		Monitors: func(ctx context.Context) ([]record.Monitor, string) {
			return display.Monitors(ctx, caller)
		},
		Launcher:                launch.New(caller, os.Environ()),
		WorkspacesOnlyOnPrimary: daemon.WorkspacesOnlyOnPrimary(os.Environ()),
		Now:                     time.Now,
		Sleep:                   time.Sleep,
		SerialKey:               machineID(),
		Files:                   files,
		Parents:                 func(pid uint32) []uint32 { return procctx.ParentPIDs(procctx.OS(), pid) },
		ContainerOf:             func(pid uint32) string { return procctx.Container(procctx.OS(), pid) },
		RecordingOpen:           recordingOpen,
	})
}

// checkAutostartGUI turns autostart off if the GUI it starts is not installed
// any more (specs/autostart-profile FR-1112), once at every start, after the
// bus name is owned. A failure is logged; the daemon goes on.
func checkAutostartGUI(files sync.Locker, getenv func(string) string, lookPath func(string) (string, error), log io.Writer) {
	files.Lock()
	defer files.Unlock()
	cleared, err := autostart.CheckGUI(getenv, lookPath)
	switch {
	case err != nil:
		fmt.Fprintln(log, "preppyd: autostart check:", err)
	case cleared:
		fmt.Fprintln(log, "preppyd: autostart turned off: "+autostart.GUIBinary+" is not installed")
	}
}
