// SPDX-License-Identifier: GPL-2.0-or-later

// Package resolve is Layer 0 of the restore (specs/restore FR-302,
// design.md D): it picks how to start a recorded window's application from
// its AppID and .desktop file, not from how it was started when recorded.
//
// Resolve is pure: the file system, the environment and the PATH lookup are
// passed in, nothing is started.
package resolve

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/redact"
)

// Method is how a window's application is started (docs/protocol.md §3.2
// plan "method").
type Method string

const (
	// MethodNone: the window is skipped (Launch.Reason says why).
	MethodNone Method = ""
	// MethodDBus: org.freedesktop.Application.Activate on BusName/ObjectPath.
	MethodDBus Method = "dbus"
	// MethodExec: Argv in Dir.
	MethodExec Method = "exec"
	// MethodTerminal: Argv in Dir opens a terminal window in the recorded
	// shell's cwd (record FR-217).
	MethodTerminal Method = "terminal"
	// MethodNautilus: a new Files window at Locations[0]
	// (org.gtk.Application.Open with hint "new-window" on BusName/ObjectPath),
	// then org.freedesktop.FileManager1.ShowFolders(Locations[1:]) for the
	// other tabs (record FR-218, restore FR-302a; Spike 07).
	MethodNautilus Method = "nautilus"
)

// nautilusID is the AppID whose windows reopen at their folders.
const nautilusID = "org.gnome.Nautilus.desktop"

// NautilusNoLocation is the plan warning of a Files window without recorded
// locations (absent or ambiguous; FR-302a).
const NautilusNoLocation = "Files location unknown, opens at the default folder"

// Launch is the resolved way to start one recorded window.
type Launch struct {
	Method Method
	// Reason is why the window is skipped (Method == MethodNone).
	Reason string
	// DesktopID and DesktopFile are the .desktop file used.
	DesktopID, DesktopFile string
	// BusName and ObjectPath are for MethodDBus and MethodNautilus: the
	// D-Bus name is the desktop id without ".desktop".
	BusName, ObjectPath string
	// Argv and Dir are for MethodExec and MethodTerminal.
	Argv []string
	Dir  string
	// Locations are for MethodNautilus: the window's tabs in order.
	Locations []string
	// Action is the org.freedesktop.Application action activated instead
	// of Activate (MethodDBus); "" is Activate.
	Action string
	// Command is what the plan shows (docs/protocol.md §3.2 "command"):
	// secrets masked.
	Command string
	// NewWindow: the .desktop declares a "new-window" action (Actions= and
	// [Desktop Action new-window]); NewWindowArgv is its Exec, nil if
	// invalid. See ForNewWindow.
	NewWindow     bool
	NewWindowArgv []string
	// Documents are the documents given to the application, as the plan
	// shows them: local files as paths, other URIs as they are
	// (open-documents FR-504). The form the application takes is in Argv
	// (MethodExec) or URIs (MethodDBus).
	Documents []string
	// URIs, for MethodDBus: org.freedesktop.Application.Open(URIs) instead
	// of Activate (open-documents FR-502).
	URIs []string
	// Warnings go to the pre-check report (FR-303).
	Warnings []string
	// Container is the toolbox container the application is started in
	// (toolbox-apps FR-703); "" if not on the toolbox path. Its windows are
	// matched by wm_class and container (FR-707).
	Container string
}

// maskLocation is a Nautilus location as the plan shows it: a password in the
// URI and secret query parameters masked like argv (FR-209; security audit
// P-10). Locations holds the location unchanged: Files needs it to connect.
func maskLocation(loc string) string { return redact.Argv([]string{loc})[0] }

// Env is the outside world of Resolve.
type Env struct {
	// Getenv reads the session environment: HOME, XDG_DATA_HOME,
	// XDG_DATA_DIRS, XDG_CURRENT_DESKTOP.
	Getenv func(string) string
	// Root is the file system at "/" (os.DirFS("/")).
	Root fs.FS
	// LookPath reports whether a program name is found in PATH (or an
	// absolute path exists and is executable).
	LookPath func(string) bool
	// ContainerExists reports whether a toolbox container exists (it may
	// be stopped; toolbox-apps FR-706, tasks.md K-T2). err: it could not
	// be checked. nil: not checked.
	ContainerExists func(name string) (bool, error)

	// cache is set by ResolveAll for the windows of one recording.
	cache *resolveCache
}

// resolveCache holds what ResolveAll asks only once for all windows of a
// recording: the toolbox shortcuts and whether a container exists (security
// audit V-08: a recording with many toolbox windows must not start podman
// and scan the data directories for each).
type resolveCache struct {
	shortcuts map[string][]shortcut
	exists    map[string]existsResult
}

type existsResult struct {
	ok  bool
	err error
}

// ResolveAll is Resolve for every window of a recording, in order. The
// toolbox lookups are shared between the windows.
func ResolveAll(ws []record.Window, env Env) []Launch {
	env.cache = &resolveCache{exists: map[string]existsResult{}}
	out := make([]Launch, len(ws))
	for i, w := range ws {
		out[i] = Resolve(w, env)
	}
	return out
}

// terminalFlags opens a new window of a known terminal in a directory, when
// xdg-terminal-exec is not installed (user decision 2026-12-14). The key is
// the base name of the .desktop Exec program.
var terminalFlags = map[string]func(dir string) []string{
	"ptyxis":         func(d string) []string { return []string{"--new-window", "-d", d} },
	"gnome-terminal": func(d string) []string { return []string{"--window", "--working-directory=" + d} },
	"kgx":            func(d string) []string { return []string{"--working-directory=" + d} },
	"konsole":        func(d string) []string { return []string{"--workdir", d} },
}

// Resolve picks the start method of w (FR-302, FR-303 cwd part):
//
//  1. the desktop id from app_id, else sandboxed_app_id, else
//     gtk_application_id (+ ".desktop"); none, or a "window:N" id → skip;
//  2. the .desktop file in the XDG data directories (Flatpak exports too);
//     missing, Hidden, Type ≠ Application, not shown in XDG_CURRENT_DESKTOP,
//     TryExec not found → skip;
//  3. Nautilus with recorded locations → nautilus (FR-302a); without, a
//     warning and the normal start below;
//  4. a process with recorded terminals → terminal in the shell's cwd
//     (home and a warning if ambiguous, unknown or gone);
//  5. DBusActivatable=true → dbus; else exec of Exec= with no files;
//  6. for dbus and exec, the documents of the recorded argv (withDocuments,
//     open-documents FR-501…FR-503).
//
// A window whose process ran in a toolbox container takes the toolbox path
// instead, even when its AppID names a .desktop file (resolveToolbox;
// toolbox-apps FR-703).
func Resolve(w record.Window, env Env) Launch {
	if w.Container != nil && *w.Container != "" {
		return resolveToolbox(w, env)
	}
	id, why := desktopID(w)
	if id == "" {
		return Launch{Reason: why}
	}
	e, ok, err := findDesktop(env.Root, dataDirs(env.Getenv), id)
	switch {
	case err != nil:
		return Launch{DesktopID: id, Reason: "could not read .desktop: " + err.Error()}
	case !ok:
		return Launch{DesktopID: id, Reason: "no .desktop file: " + id}
	}
	l := Launch{DesktopID: id, DesktopFile: e.File}
	if l.Reason = unusable(e, env); l.Reason != "" {
		return l
	}
	l.BusName = strings.TrimSuffix(id, ".desktop")
	l.ObjectPath = objectPath(l.BusName)
	home := env.Getenv("HOME")

	if id == nautilusID && len(w.Locations) > 0 {
		l.Method = MethodNautilus
		l.Locations = append([]string(nil), w.Locations...)
		l.Command = "Files: " + maskLocation(w.Locations[0])
		if n := len(w.Locations) - 1; n == 1 {
			l.Command += " (+1 tab)"
		} else if n > 1 {
			l.Command += fmt.Sprintf(" (+%d tabs)", n)
		}
		for _, loc := range w.Locations {
			if !strings.HasPrefix(loc, "file://") {
				// Security audit V-04: Files will connect to it.
				l.Warnings = append(l.Warnings, "network location, Files will connect to it: "+maskLocation(loc))
			}
		}
		return l
	}
	// A Files window without locations opens without documents
	// (open-documents FR-505): the argv is of the Files process, i.e. of its
	// first window only.
	docs := withDocuments
	if id == nautilusID {
		l.Warnings = append(l.Warnings, NautilusNoLocation)
		docs = func(l Launch, _ entry, _ record.Window, _ Env) Launch { return l }
	}

	if w.Process != nil && len(w.Process.Terminals) > 0 {
		return terminal(l, e, w.Process, env, home)
	}

	newWindow(&l, e)

	if e.bool("DBusActivatable") {
		l.Method = MethodDBus
		l.Command = "D-Bus activation: " + l.BusName
		return docs(l, e, w, env)
	}
	argv, err := execArgv(e.str("Exec"), e)
	if err != nil {
		l.Reason = "invalid .desktop Exec: " + err.Error()
		return l
	}
	l.Method = MethodExec
	l.Argv = argv
	l.Dir = home
	if p := e.str("Path"); path.IsAbs(p) {
		l.Dir = p
	}
	l.Command = strings.Join(redact.Argv(argv), " ")
	return docs(l, e, w, env)
}

// newWindow sets NewWindow and NewWindowArgv from e's "new-window" action
// (FR-302).
func newWindow(l *Launch, e entry) {
	if slices.Contains(e.list("Actions"), "new-window") && e.str(newWindowExec) != "" {
		l.NewWindow = true
		if argv, err := execArgv(e.str(newWindowExec), e); err == nil {
			l.NewWindowArgv = argv
		}
	}
}

// NewWindowAction is the .desktop action that opens a new window of a
// running application.
const NewWindowAction = "new-window"

// ForNewWindow is l for another window of an application that this restore
// already started (FR-302, FR-311): single-instance applications answer a
// second Activate by raising their window. With a "new-window" action:
// MethodDBus activates the action (ActivateAction), MethodExec runs the
// action's Exec. ok is false for other methods and without the action.
func (l Launch) ForNewWindow() (Launch, bool) {
	switch {
	case !l.NewWindow:
		return l, false
	case l.Method == MethodDBus:
		l.Action = NewWindowAction
		l.Command += " (" + NewWindowAction + ")"
		return l, true
	case l.Method == MethodExec && len(l.NewWindowArgv) > 0:
		l.Argv = slices.Clone(l.NewWindowArgv)
		l.Command = strings.Join(redact.Argv(l.Argv), " ") + " (" + NewWindowAction + ")"
		return l, true
	}
	return l, false
}

func terminal(l Launch, e entry, p *record.Process, env Env, home string) Launch {
	dir := home
	switch {
	case p.TerminalsAmbiguous || len(p.Terminals) > 1:
		l.Warnings = append(l.Warnings, "terminal match is ambiguous; will open in the home directory")
	case p.Terminals[0].Cwd == nil:
		l.Warnings = append(l.Warnings, "terminal cwd unknown; will open in the home directory")
	case !isDir(env.Root, *p.Terminals[0].Cwd):
		l.Warnings = append(l.Warnings, "terminal cwd is missing: "+*p.Terminals[0].Cwd+"; will open in the home directory")
	default:
		dir = *p.Terminals[0].Cwd
	}
	if home != "" && dir != home && !strings.HasPrefix(dir, home+"/") {
		// Security audit V-04: shell prompt tools may run code from the
		// directory a terminal opens in.
		l.Warnings = append(l.Warnings, "terminal will open outside the home directory: "+dir)
	}
	l.Method = MethodTerminal
	l.Dir = dir
	switch argv, err := execArgv(e.str("Exec"), e); {
	case env.LookPath("xdg-terminal-exec"):
		l.Argv = []string{"xdg-terminal-exec", "--dir=" + dir}
	case err != nil:
		l.Method, l.Reason = MethodNone, "invalid .desktop Exec: "+err.Error()
		return l
	case terminalFlags[path.Base(argv[0])] != nil:
		l.Argv = append([]string{argv[0]}, terminalFlags[path.Base(argv[0])](dir)...)
	default:
		l.Argv = argv
	}
	l.Command = "terminal (" + dir + "): " + strings.Join(redact.Argv(l.Argv), " ")
	return l
}

// desktopID is the desktop file id of w, or "" and the reason. An id that
// is not a valid desktop file id (validDesktopID) is refused: the recording
// is not trusted.
func desktopID(w record.Window) (string, string) {
	id, reason := rawDesktopID(w)
	if id != "" && !validDesktopID(id) {
		return "", fmt.Sprintf("invalid application id %q", id)
	}
	return id, reason
}

func rawDesktopID(w record.Window) (string, string) {
	if w.AppID != nil && *w.AppID != "" {
		if strings.HasPrefix(*w.AppID, "window:") {
			return "", "temporary AppID (" + *w.AppID + "): application not recognized"
		}
		return *w.AppID, ""
	}
	for _, s := range []*string{w.SandboxedAppID, w.GtkApplicationID} {
		if s != nil && *s != "" {
			return *s + ".desktop", ""
		}
	}
	return "", "no AppID"
}

// objectPath is the D-Bus object path of an application id (Desktop Entry
// Specification "D-Bus Activation"): "." → "/", "-" → "_".
func objectPath(busName string) string {
	return "/" + strings.NewReplacer(".", "/", "-", "_").Replace(busName)
}

func isDir(root fs.FS, p string) bool {
	if !path.IsAbs(p) {
		return false
	}
	fi, err := fs.Stat(root, rel(p))
	return err == nil && fi.IsDir()
}
