// SPDX-License-Identifier: GPL-2.0-or-later

package resolve

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
)

// codeDevToolbox is the user's shortcut on the test VM (2026-12-18).
const codeDevToolbox = `[Desktop Entry]
Name=Visual Studio Code dev (Toolbox)
Exec=toolbox run --container dev-vscode -- code
Terminal=false
Type=Application
Categories=Development;IDE;
`

func desktop(exec string, extra ...string) *fstest.MapFile {
	s := "[Desktop Entry]\nName=X\nType=Application\nExec=" + exec + "\n" + strings.Join(extra, "\n") + "\n"
	return &fstest.MapFile{Data: []byte(s)}
}

// toolboxWorld has the user's VS Code shortcut in ~/.local/share and an
// existing container dev-vscode.
func toolboxWorld() (*world, map[string]bool) {
	w := newWorld()
	w.fs["home/u/.local/share/applications/code-dev-toolbox.desktop"] = &fstest.MapFile{Data: []byte(codeDevToolbox)}
	containers := map[string]bool{"dev-vscode": true, "other": true}
	return w, containers
}

func toolboxEnv(w *world, containers map[string]bool) Env {
	env := w.Env()
	env.ContainerExists = func(n string) (bool, error) { return containers[n], nil }
	return env
}

// toolboxWin is a window whose process ran /usr/share/code/code in the
// container.
func toolboxWin(appID, container, argv0, wmClass string) record.Window {
	w := win(appID)
	w.Container = str(container)
	if wmClass != "" {
		w.WMClass = str(wmClass)
	}
	if argv0 != "" {
		w.Process = &record.Process{PID: 40, Argv: []string{argv0, "--secret-token=x"}}
	}
	return w
}

// AC-705 (unit): the command is the shortcut's Exec; container and desktop id
// are set; nothing of the recorded argv is in the command.
func TestResolveToolbox(t *testing.T) {
	w, c := toolboxWorld()
	l := Resolve(toolboxWin("window:4", "dev-vscode", "/usr/share/code/code", "com.microsoft.VSCode"), toolboxEnv(w, c))
	want := Launch{
		Method: MethodExec, Container: "dev-vscode",
		DesktopID:   "code-dev-toolbox.desktop",
		DesktopFile: "/home/u/.local/share/applications/code-dev-toolbox.desktop",
		Argv:        []string{"toolbox", "run", "--container", "dev-vscode", "--", "code"},
		Dir:         "/home/u",
		Command:     "toolbox run --container dev-vscode -- code",
	}
	if !reflect.DeepEqual(l, want) {
		t.Errorf("Resolve =\n%+v\nwant\n%+v", l, want)
	}
}

// AC-703 (unit): the toolbox path wins even when GNOME recognized the window
// through a .desktop file (StartupWMClass) that would be D-Bus activated.
func TestResolveToolboxPriority(t *testing.T) {
	w, c := toolboxWorld()
	l := Resolve(toolboxWin("org.gnome.TextEditor.desktop", "dev-vscode", "/usr/share/code/code", ""), toolboxEnv(w, c))
	if l.Method != MethodExec || l.Container != "dev-vscode" || l.DesktopID != "code-dev-toolbox.desktop" {
		t.Errorf("Resolve = %+v", l)
	}
}

// AC-704 (unit, step 1): among two shortcuts of the container, the one whose
// program has the recorded argv[0]'s base name.
func TestResolveToolboxByProgram(t *testing.T) {
	w, c := toolboxWorld()
	w.fs["home/u/.local/share/applications/a-dbeaver.desktop"] = desktop("toolbox run -c dev-vscode dbeaver")
	l := Resolve(toolboxWin("window:4", "dev-vscode", "/usr/share/code/code", ""), toolboxEnv(w, c))
	if l.DesktopID != "code-dev-toolbox.desktop" || len(l.Warnings) != 0 {
		t.Errorf("VS Code: %+v", l)
	}
	l = Resolve(toolboxWin("window:5", "dev-vscode", "/usr/bin/dbeaver", ""), toolboxEnv(w, c))
	if l.DesktopID != "a-dbeaver.desktop" {
		t.Errorf("dbeaver: %+v", l)
	}
}

// AC-704b (unit, step 2): the program name differs; StartupWMClass decides.
func TestResolveToolboxByWMClass(t *testing.T) {
	w, c := toolboxWorld()
	w.fs["home/u/.local/share/applications/chrome-dev.desktop"] = desktop("toolbox run --container=dev-vscode google-chrome", "StartupWMClass=google-chrome")
	l := Resolve(toolboxWin("window:6", "dev-vscode", "/opt/google/chrome/chrome", "google-chrome"), toolboxEnv(w, c))
	if l.DesktopID != "chrome-dev.desktop" {
		t.Errorf("Resolve = %+v", l)
	}
}

// AC-704c (unit, step 3): the only shortcut of the container is used.
func TestResolveToolboxOnly(t *testing.T) {
	w, c := toolboxWorld()
	l := Resolve(toolboxWin("window:6", "dev-vscode", "/opt/x/y", "z"), toolboxEnv(w, c))
	if l.DesktopID != "code-dev-toolbox.desktop" || l.Method != MethodExec {
		t.Errorf("Resolve = %+v", l)
	}
}

// AC-704d (unit): two files match in step 1: the first in XDG order (data
// directory order, then id), with a warning naming the other. A shortcut of
// another container, a hidden one and a non-toolbox Exec are no candidates.
func TestResolveToolboxSeveral(t *testing.T) {
	w, c := toolboxWorld()
	w.fs["usr/share/applications/aaa-code.desktop"] = desktop("toolbox run -c dev-vscode code")
	w.fs["home/u/.local/share/applications/zz/code.desktop"] = desktop("toolbox run -c dev-vscode -- code --new-window")
	w.fs["home/u/.local/share/applications/other-code.desktop"] = desktop("toolbox run -c other code")
	w.fs["home/u/.local/share/applications/hidden-code.desktop"] = desktop("toolbox run -c dev-vscode code", "Hidden=true")
	w.fs["home/u/.local/share/applications/host-code.desktop"] = desktop("code")
	l := Resolve(toolboxWin("window:4", "dev-vscode", "/usr/share/code/code", ""), toolboxEnv(w, c))
	if l.DesktopID != "code-dev-toolbox.desktop" {
		t.Errorf("DesktopID = %q", l.DesktopID)
	}
	want := []string{"several .desktop shortcuts match toolbox container dev-vscode: using code-dev-toolbox.desktop, not zz-code.desktop, aaa-code.desktop"}
	if !reflect.DeepEqual(l.Warnings, want) {
		t.Errorf("Warnings = %q, want %q", l.Warnings, want)
	}
}

// AC-706 (unit, FR-706a): no shortcut → skipped, the reason names the
// container, argv[0] and wm_class.
func TestResolveToolboxNoShortcut(t *testing.T) {
	w, c := toolboxWorld()
	l := Resolve(toolboxWin("window:4", "other", "/usr/share/code/code", "com.microsoft.VSCode"), toolboxEnv(w, c))
	if l.Method != MethodNone {
		t.Fatalf("Resolve = %+v", l)
	}
	for _, s := range []string{"other", "/usr/share/code/code", "com.microsoft.VSCode"} {
		if !strings.Contains(l.Reason, s) {
			t.Errorf("Reason %q does not name %q", l.Reason, s)
		}
	}
}

// AC-706b (unit, FR-706b): the container is gone → skipped, named. A failed
// check is a warning, not a skip (K-T2).
func TestResolveToolboxContainerGone(t *testing.T) {
	w, c := toolboxWorld()
	delete(c, "dev-vscode")
	l := Resolve(toolboxWin("window:4", "dev-vscode", "/usr/share/code/code", ""), toolboxEnv(w, c))
	if l.Method != MethodNone || l.Reason != "toolbox container does not exist: dev-vscode" {
		t.Errorf("gone: %+v", l)
	}
	env := w.Env()
	env.ContainerExists = func(string) (bool, error) { return false, errors.New("podman not found") }
	l = Resolve(toolboxWin("window:4", "dev-vscode", "/usr/share/code/code", ""), env)
	if l.Method != MethodExec || len(l.Warnings) != 1 || !strings.Contains(l.Warnings[0], "podman not found") {
		t.Errorf("check failed: %+v", l)
	}
}

// The recording is not trusted: a container name that podman would read as
// an option, or with a path, is refused before anything is run.
func TestResolveToolboxBadName(t *testing.T) {
	w, c := toolboxWorld()
	called := false
	env := toolboxEnv(w, c)
	env.ContainerExists = func(string) (bool, error) { called = true; return true, nil }
	for _, n := range []string{"--help", "../x", "a b", "-c"} {
		l := Resolve(toolboxWin("window:4", n, "/usr/share/code/code", ""), env)
		if l.Method != MethodNone || !strings.Contains(l.Reason, "invalid container name") {
			t.Errorf("%q: %+v", n, l)
		}
	}
	if called {
		t.Error("ContainerExists was called with an invalid name")
	}
}

// K-T4: parsing `toolbox run` Exec values.
func TestToolboxRun(t *testing.T) {
	cases := []struct {
		argv            []string
		container, prog string
		ok              bool
	}{
		{[]string{"toolbox", "run", "--container", "a", "--", "code"}, "a", "code", true},
		{[]string{"/usr/bin/toolbox", "run", "-c", "a", "code", "--new-window"}, "a", "code", true},
		{[]string{"toolbox", "run", "--container=a", "code"}, "a", "code", true},
		{[]string{"toolbox", "run", "-d", "fedora", "-r", "45", "-c", "a", "code"}, "a", "code", true},
		{[]string{"toolbox", "run", "--preserve-fds", "3", "-c", "a", "code"}, "a", "code", true},
		{[]string{"toolbox", "run", "code"}, "", "", false},
		{[]string{"toolbox", "run", "--unknown", "-c", "a", "code"}, "", "", false},
		{[]string{"toolbox", "run", "-c=a", "code"}, "", "", false},
		{[]string{"toolbox", "run", "-c", "a", "--"}, "", "", false},
		{[]string{"toolbox", "run", "-c"}, "", "", false},
		{[]string{"toolbox", "enter", "-c", "a"}, "", "", false},
		{[]string{"distrobox", "run", "-c", "a", "code"}, "", "", false},
	}
	for _, c := range cases {
		cont, prog, ok := toolboxRun(c.argv)
		if ok != c.ok || (ok && (cont != c.container || prog != c.prog)) {
			t.Errorf("%q: %q %q %v, want %q %q %v", c.argv, cont, prog, ok, c.container, c.prog, c.ok)
		}
	}
}

// A second window of the same shortcut uses its new-window action (K-T6).
func TestResolveToolboxNewWindow(t *testing.T) {
	w, c := toolboxWorld()
	w.fs["home/u/.local/share/applications/code-dev-toolbox.desktop"] = &fstest.MapFile{Data: []byte(codeDevToolbox +
		"Actions=new-window;\n\n[Desktop Action new-window]\nExec=toolbox run --container dev-vscode -- code --new-window\n")}
	l := Resolve(toolboxWin("window:4", "dev-vscode", "/usr/share/code/code", ""), toolboxEnv(w, c))
	nw, ok := l.ForNewWindow()
	if !ok || !reflect.DeepEqual(nw.Argv, []string{"toolbox", "run", "--container", "dev-vscode", "--", "code", "--new-window"}) {
		t.Errorf("ForNewWindow = %+v, %v", nw, ok)
	}
}
