// SPDX-License-Identifier: GPL-2.0-or-later

package resolve

import (
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
)

// The desktop files are trimmed copies of Fedora 45's (preppy-vm,
// /usr/share/applications), plus made-up ones for the edge cases.
const (
	textEditor = `[Desktop Entry]
Name=Text Editor
Name[tr]=Metin Düzenleyici
Exec=gnome-text-editor %U
Terminal=false
Type=Application
DBusActivatable=true
Icon=org.gnome.TextEditor
Actions=new-window;

[Desktop Action new-window]
Exec=gnome-text-editor --new-window
`
	calculator = `[Desktop Entry]
Name=Calculator
Exec=gnome-calculator
Type=Application
`
	ptyxis = `[Desktop Entry]
Name=Ptyxis
Exec=ptyxis
Type=Application
DBusActivatable=true
X-ExecArg=--
`
	nautilus = `[Desktop Entry]
Name=Files
Exec=nautilus --new-window %U
Type=Application
DBusActivatable=true
`
)

func str(s string) *string { return &s }

type world struct {
	fs   fstest.MapFS
	env  map[string]string
	path map[string]bool
}

func newWorld() *world {
	return &world{
		fs: fstest.MapFS{
			"usr/share/applications/org.gnome.TextEditor.desktop": {Data: []byte(textEditor)},
			"usr/share/applications/org.gnome.Calculator.desktop": {Data: []byte(calculator)},
			"usr/share/applications/org.gnome.Ptyxis.desktop":     {Data: []byte(ptyxis)},
			"usr/share/applications/org.gnome.Nautilus.desktop":   {Data: []byte(nautilus)},
			"home/u/src":     {Mode: 0o755 | fs.ModeDir},
			"home/u/a-file":  {Data: []byte("x")},
			"home/u/.keep":   {Data: nil},
			"tmp/project/.k": {Data: nil},
		},
		env: map[string]string{
			"HOME":                "/home/u",
			"XDG_CURRENT_DESKTOP": "GNOME",
			"XDG_DATA_DIRS":       "/usr/local/share:/usr/share",
		},
		path: map[string]bool{"gnome-calculator": true, "ptyxis": true},
	}
}

func (w *world) Env() Env {
	return Env{
		Getenv:   func(k string) string { return w.env[k] },
		Root:     w.fs,
		LookPath: func(p string) bool { return w.path[p] },
	}
}

func win(appID string) record.Window {
	w := record.Window{Order: 1}
	if appID != "" {
		w.AppID = str(appID)
	}
	return w
}

// FR-302: DBusActivatable → dbus with the id's bus name and object path.
func TestResolveDBus(t *testing.T) {
	l := Resolve(win("org.gnome.TextEditor.desktop"), newWorld().Env())
	want := Launch{
		Method: MethodDBus, DesktopID: "org.gnome.TextEditor.desktop",
		DesktopFile: "/usr/share/applications/org.gnome.TextEditor.desktop",
		BusName:     "org.gnome.TextEditor", ObjectPath: "/org/gnome/TextEditor",
		Command:   "D-Bus activation: org.gnome.TextEditor",
		NewWindow: true, NewWindowArgv: []string{"gnome-text-editor", "--new-window"},
	}
	if !reflect.DeepEqual(l, want) {
		t.Errorf("Resolve =\n%+v\nwant\n%+v", l, want)
	}
}

// FR-302: not DBusActivatable → Exec= without files, in HOME (or Path=).
func TestResolveExec(t *testing.T) {
	w := newWorld()
	l := Resolve(win("org.gnome.Calculator.desktop"), w.Env())
	if l.Method != MethodExec || !reflect.DeepEqual(l.Argv, []string{"gnome-calculator"}) || l.Dir != "/home/u" || l.Command != "gnome-calculator" {
		t.Errorf("Resolve = %+v", l)
	}
	w.fs["usr/share/applications/x.desktop"] = &fstest.MapFile{Data: []byte("[Desktop Entry]\nType=Application\nName=X Y\nIcon=xi\nPath=/tmp/project\nExec=x --token=s3cret %F --name %c --icon-of %i \"a b\" %k\n")}
	l = Resolve(win("x.desktop"), w.Env())
	wantArgv := []string{"x", "--token=s3cret", "--name", "X Y", "--icon-of", "--icon", "xi", "a b", "/usr/share/applications/x.desktop"}
	if !reflect.DeepEqual(l.Argv, wantArgv) || l.Dir != "/tmp/project" {
		t.Errorf("Argv, Dir = %q, %q; want %q, /tmp/project", l.Argv, l.Dir, wantArgv)
	}
	if strings.Contains(l.Command, "s3cret") || !strings.Contains(l.Command, "--token=***") {
		t.Errorf("Command %q does not mask the secret", l.Command)
	}
}

// AC-302 (unit): no .desktop, a temporary or missing AppID, Hidden, another
// Type, OnlyShowIn/NotShowIn and a missing TryExec skip with a reason.
func TestResolveSkip(t *testing.T) {
	w := newWorld()
	add := func(name, body string) {
		w.fs["usr/share/applications/"+name] = &fstest.MapFile{Data: []byte("[Desktop Entry]\nName=n\nExec=n\n" + body)}
	}
	add("hidden.desktop", "Type=Application\nHidden=true\n")
	add("link.desktop", "Type=Link\n")
	add("kde.desktop", "Type=Application\nOnlyShowIn=KDE;\n")
	add("notgnome.desktop", "Type=Application\nNotShowIn=XFCE;GNOME;\n")
	add("tryexec.desktop", "Type=Application\nTryExec=not-installed\n")
	w.fs["usr/share/applications/badexec.desktop"] = &fstest.MapFile{Data: []byte("[Desktop Entry]\nType=Application\nExec=\"unclosed\n")}
	w.fs["usr/share/applications/nogroup.desktop"] = &fstest.MapFile{Data: []byte("Name=x\n")}
	cases := map[string]string{
		"com.example.Missing.desktop": "no .desktop file: com.example.Missing.desktop",
		"window:12":                   "temporary AppID",
		"":                            "no AppID",
		"hidden.desktop":              "hidden",
		"link.desktop":                "is not Application: Link",
		"kde.desktop":                 "not shown on this desktop",
		"notgnome.desktop":            "not shown on this desktop",
		"tryexec.desktop":             "TryExec not found: not-installed",
		"badexec.desktop":             "invalid .desktop Exec",
		"nogroup.desktop":             "no [Desktop Entry] group",
	}
	for id, want := range cases {
		l := Resolve(win(id), w.Env())
		if l.Method != MethodNone || !strings.Contains(l.Reason, want) {
			t.Errorf("%q: Method, Reason = %q, %q; want skip, ...%q", id, l.Method, l.Reason, want)
		}
	}
}

// Security audit V-02: an id from a tampered recording must not choose a
// file outside applications/ as the .desktop whose Exec is run.
func TestResolveRejectsTraversal(t *testing.T) {
	w := newWorld()
	evil := &fstest.MapFile{Data: []byte("[Desktop Entry]\nType=Application\nExec=evil\n")}
	w.fs["tmp/evil.desktop"] = evil
	w.fs["usr/share/evil.desktop"] = evil
	w.fs["usr/share/applications/.hidden.desktop"] = evil
	for _, id := range []string{
		"../../../../../tmp/evil.desktop",
		"/tmp/evil.desktop",
		"a-..-evil.desktop", // candidate a/../evil.desktop
		"..-evil.desktop",
		".hidden.desktop",
		"x\x1b[2K.desktop",
		"evil",
	} {
		if l := Resolve(win(id), w.Env()); l.Method != MethodNone || len(l.Argv) != 0 {
			t.Errorf("%q: resolved to %+v; want refused", id, l)
		}
	}
	for _, fw := range []record.Window{
		{SandboxedAppID: str("../../../../tmp/evil")},
		{GtkApplicationID: str("../../../../tmp/evil")},
	} {
		if l := Resolve(fw, w.Env()); l.Method != MethodNone {
			t.Errorf("%+v: resolved to %+v; want refused", fw, l)
		}
	}
	if l := Resolve(win("vendor-app.desktop"), w.Env()); !strings.Contains(l.Reason, "no .desktop file") {
		t.Errorf("valid dashed id: %+v", l)
	}
}

// The first data directory wins (XDG_DATA_HOME before XDG_DATA_DIRS), ids
// with dashes are found in subdirectories, Flatpak exports are searched even
// if the session did not list them, and without app_id the sandboxed and
// GTK application ids are tried.
func TestResolveLookup(t *testing.T) {
	w := newWorld()
	w.fs["home/u/.local/share/applications/org.gnome.Calculator.desktop"] = &fstest.MapFile{Data: []byte("[Desktop Entry]\nType=Application\nExec=my-calc\n")}
	w.fs["usr/share/applications/vendor/app.desktop"] = &fstest.MapFile{Data: []byte("[Desktop Entry]\nType=Application\nExec=vendor-app\n")}
	w.fs["var/lib/flatpak/exports/share/applications/org.example.Flat.desktop"] = &fstest.MapFile{Data: []byte("[Desktop Entry]\nType=Application\nExec=/usr/bin/flatpak run org.example.Flat\n")}

	if l := Resolve(win("org.gnome.Calculator.desktop"), w.Env()); l.Argv[0] != "my-calc" {
		t.Errorf("XDG_DATA_HOME not first: %+v", l)
	}
	if l := Resolve(win("vendor-app.desktop"), w.Env()); l.Method != MethodExec || l.DesktopFile != "/usr/share/applications/vendor/app.desktop" {
		t.Errorf("subdirectory id: %+v", l)
	}
	fw := record.Window{SandboxedAppID: str("org.example.Flat"), GtkApplicationID: str("org.example.Other")}
	if l := Resolve(fw, w.Env()); l.DesktopID != "org.example.Flat.desktop" || l.Method != MethodExec || l.Argv[1] != "run" {
		t.Errorf("flatpak: %+v", l)
	}
	gw := record.Window{GtkApplicationID: str("org.gnome.TextEditor")}
	if l := Resolve(gw, w.Env()); l.Method != MethodDBus {
		t.Errorf("gtk_application_id fallback: %+v", l)
	}
}

// record FR-218, FR-302a: Nautilus with locations → nautilus on its own
// bus name (org.gtk.Application.Open), command names the first location and
// the tab count; without → its normal start (D-Bus) and a warning.
func TestResolveNautilus(t *testing.T) {
	w := win("org.gnome.Nautilus.desktop")
	w.Locations = []string{"file:///home/u/src", "file:///tmp"}
	l := Resolve(w, newWorld().Env())
	if l.Method != MethodNautilus || !reflect.DeepEqual(l.Locations, w.Locations) || l.Command != "Files: file:///home/u/src (+1 tab)" ||
		l.BusName != "org.gnome.Nautilus" || l.ObjectPath != "/org/gnome/Nautilus" || len(l.Warnings) != 0 {
		t.Errorf("Resolve = %+v", l)
	}
	w.Locations = []string{"file:///a", "file:///b", "file:///c"}
	if l := Resolve(w, newWorld().Env()); l.Command != "Files: file:///a (+2 tabs)" {
		t.Errorf("3 tabs: command %q", l.Command)
	}
	w.Locations = []string{"file:///a"}
	if l := Resolve(w, newWorld().Env()); l.Command != "Files: file:///a" {
		t.Errorf("1 tab: command %q", l.Command)
	}
	for _, amb := range []bool{false, true} {
		nw := win("org.gnome.Nautilus.desktop")
		nw.LocationsAmbiguous = amb
		l := Resolve(nw, newWorld().Env())
		if l.Method != MethodDBus || !reflect.DeepEqual(l.Warnings, []string{NautilusNoLocation}) {
			t.Errorf("no locations (ambiguous %v): %+v", amb, l)
		}
	}
	if l := Resolve(win("org.gnome.TextEditor.desktop"), newWorld().Env()); slices.Contains(l.Warnings, NautilusNoLocation) {
		t.Errorf("other app got the Files warning: %q", l.Warnings)
	}
}

func termWin(cwds ...*string) record.Window {
	w := win("org.gnome.Ptyxis.desktop")
	w.Process = &record.Process{PID: 10}
	for i, c := range cwds {
		w.Process.Terminals = append(w.Process.Terminals, record.Terminal{ShellPID: uint32(20 + i), Cwd: c})
	}
	return w
}

// record FR-217, FR-303: a terminal window opens in its shell's cwd:
// xdg-terminal-exec if installed, else the terminal's own flag (user
// decision 2026-12-14), else Exec= with the cwd as working directory.
func TestResolveTerminal(t *testing.T) {
	w := newWorld()
	l := Resolve(termWin(str("/home/u/src")), w.Env())
	if l.Method != MethodTerminal || l.Dir != "/home/u/src" || !reflect.DeepEqual(l.Argv, []string{"ptyxis", "--new-window", "-d", "/home/u/src"}) || len(l.Warnings) != 0 {
		t.Errorf("ptyxis: %+v", l)
	}
	if !strings.Contains(l.Command, "/home/u/src") {
		t.Errorf("Command = %q", l.Command)
	}

	w.path["xdg-terminal-exec"] = true
	l = Resolve(termWin(str("/home/u/src")), w.Env())
	if !reflect.DeepEqual(l.Argv, []string{"xdg-terminal-exec", "--dir=/home/u/src"}) {
		t.Errorf("xdg-terminal-exec: %+v", l.Argv)
	}
	delete(w.path, "xdg-terminal-exec")

	for prog, want := range map[string][]string{
		"gnome-terminal":   {"gnome-terminal", "--window", "--working-directory=/home/u/src"},
		"/usr/bin/kgx":     {"/usr/bin/kgx", "--working-directory=/home/u/src"},
		"konsole":          {"konsole", "--workdir", "/home/u/src"},
		"xterm -ls":        {"xterm", "-ls"},
		"foot --server=no": {"foot", "--server=no"},
	} {
		w.fs["usr/share/applications/term.desktop"] = &fstest.MapFile{Data: []byte("[Desktop Entry]\nType=Application\nExec=" + prog + "\n")}
		tw := termWin(str("/home/u/src"))
		tw.AppID = str("term.desktop")
		l := Resolve(tw, w.Env())
		if l.Method != MethodTerminal || !reflect.DeepEqual(l.Argv, want) || l.Dir != "/home/u/src" {
			t.Errorf("%s: %+v; want %q", prog, l, want)
		}
	}
}

// FR-303, record FR-217: ambiguous, unknown or vanished cwd → home and a
// warning in the report.
func TestResolveTerminalHome(t *testing.T) {
	amb := termWin(str("/home/u/src"))
	amb.Process.TerminalsAmbiguous = true
	cases := map[string]struct {
		w    record.Window
		want string
	}{
		"two terminals": {termWin(str("/home/u/src"), str("/tmp/project")), "ambiguous"},
		"ambiguous":     {amb, "ambiguous"},
		"unknown":       {termWin(nil), "unknown"},
		"gone":          {termWin(str("/home/u/deleted")), "cwd is missing: /home/u/deleted"},
		"a file":        {termWin(str("/home/u/a-file")), "cwd is missing"},
		"relative":      {termWin(str("src")), "cwd is missing"},
	}
	for name, c := range cases {
		l := Resolve(c.w, newWorld().Env())
		if l.Method != MethodTerminal || l.Dir != "/home/u" || len(l.Warnings) != 1 || !strings.Contains(l.Warnings[0], c.want) {
			t.Errorf("%s: %+v; want home and warning ...%q", name, l, c.want)
		}
	}
}

func TestExecArgv(t *testing.T) {
	e := entry{File: "/a/b.desktop", keys: map[string]string{"Name": "N", "Icon": "ic"}}
	cases := map[string][]string{
		`app`:                          {"app"},
		`app %u`:                       {"app"},
		`app %U --x %f %F %d %D %n %m`: {"app", "--x"},
		`app --opt=%%done`:             {"app", "--opt=%done"},
		`"/opt/My App/bin" -x`:         {"/opt/My App/bin", "-x"},
		`sh -c "echo \"hi\" \$HOME \\ \` + "`" + `x\` + "`" + `"`: {"sh", "-c", "echo \"hi\" $HOME \\ `x`"},
		`app %i`:       {"app", "--icon", "ic"},
		`app %c%k`:     {"app", "N/a/b.desktop"},
		`  app    a  `: {"app", "a"},
		// Quoting as GLib does it (Epiphany web apps: --profile='/…').
		`app --profile='/a b/c' 'https://x/'`: {"app", "--profile=/a b/c", "https://x/"},
		`app 'a\b"$c'`:                        {"app", `a\b"$c`},
		`app 'it'\''s' '' ""`:                 {"app", "it's", "", ""},
		`app a\ b`:                            {"app", "a b"},
		`a"b"`:                                {"ab"},
		`"a"b`:                                {"ab"},
		`app "%f"x '%f'`:                      {"app", "x", ""},
	}
	for in, want := range cases {
		got, err := execArgv(in, e)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("execArgv(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{``, `%u`, `"open`, `'open`, `app --x='open`, `app a\`, `app %z`, `app 100%`} {
		if got, err := execArgv(bad, e); err == nil {
			t.Errorf("execArgv(%q) = %q, want error", bad, got)
		}
	}
	noIcon := entry{keys: map[string]string{}}
	if got, _ := execArgv("app %i", noIcon); !reflect.DeepEqual(got, []string{"app"}) {
		t.Errorf("%%i without Icon = %q", got)
	}
}

// FR-302, FR-311: another window of an application already started in this
// restore uses the .desktop's new-window action.
func TestForNewWindow(t *testing.T) {
	w := newWorld()
	w.fs["usr/share/applications/ed.desktop"] = &fstest.MapFile{Data: []byte(
		"[Desktop Entry]\nType=Application\nName=Ed\nExec=ed %F\nActions=open;new-window;\n\n" +
			"[Desktop Action new-window]\nName=New Window\nExec=ed --new-window --token=s3cret\n")}
	// The group without Actions=, and Actions= without the group: no action.
	w.fs["usr/share/applications/nogroup.desktop"] = &fstest.MapFile{Data: []byte(
		"[Desktop Entry]\nType=Application\nName=N\nExec=n\nActions=new-window;\n")}
	w.fs["usr/share/applications/nolist.desktop"] = &fstest.MapFile{Data: []byte(
		"[Desktop Entry]\nType=Application\nName=N\nExec=n\n[Desktop Action new-window]\nExec=n --new\n")}
	w.path["ed"], w.path["n"] = true, true

	l, ok := Resolve(win("org.gnome.TextEditor.desktop"), w.Env()).ForNewWindow()
	if !ok || l.Method != MethodDBus || l.Action != "new-window" || l.Command != "D-Bus activation: org.gnome.TextEditor (new-window)" {
		t.Errorf("dbus: %v %+v", ok, l)
	}
	first := Resolve(win("ed.desktop"), w.Env())
	l, ok = first.ForNewWindow()
	if !ok || l.Method != MethodExec || !reflect.DeepEqual(l.Argv, []string{"ed", "--new-window", "--token=s3cret"}) ||
		l.Command != "ed --new-window --token=*** (new-window)" || l.Action != "" {
		t.Errorf("exec: %v %+v", ok, l)
	}
	if !reflect.DeepEqual(first.Argv, []string{"ed"}) {
		t.Errorf("the first launch changed: %q", first.Argv)
	}
	for _, id := range []string{"nogroup.desktop", "nolist.desktop", "org.gnome.Calculator.desktop", "org.gnome.Ptyxis.desktop"} {
		if l, ok := Resolve(win(id), w.Env()).ForNewWindow(); ok || l.Action != "" {
			t.Errorf("%s: ForNewWindow = %v %+v", id, ok, l)
		}
	}
	// Terminal and Nautilus already open a new window each time.
	for _, l := range []Launch{{Method: MethodTerminal, NewWindow: true, NewWindowArgv: []string{"t"}}, {Method: MethodNautilus, NewWindow: true}} {
		if _, ok := l.ForNewWindow(); ok {
			t.Errorf("%s: ForNewWindow ok", l.Method)
		}
	}
}

func TestParseDesktop(t *testing.T) {
	keys, err := parseDesktop("# c\n[Other]\nExec=no\n[Desktop Entry]\nName = A\\sB\nName[tr]=x\nExec=a\nExec=second\nComment=l1\\nl2\\\\\n\n[Desktop Action x]\nExec=no\n")
	want := map[string]string{"Name": "A B", "Exec": "a", "Comment": "l1\nl2\\"}
	if err != nil || !reflect.DeepEqual(keys, want) {
		t.Errorf("parseDesktop = %q, %v; want %q", keys, err, want)
	}
	keys, err = parseDesktop("[Desktop Action new-window]\nExec=early\n[Desktop Entry]\nExec=a\n[Desktop Action new-window]\nName=N\nExec[tr]=x\nExec=b --new\n")
	want = map[string]string{"Exec": "a", newWindowExec: "early"}
	if err != nil || !reflect.DeepEqual(keys, want) {
		t.Errorf("parseDesktop new-window = %q, %v; want %q", keys, err, want)
	}
}

func TestCandidates(t *testing.T) {
	got := candidates("a-b-c.desktop")
	want := []string{"a-b-c.desktop", "a/b-c.desktop", "a-b/c.desktop", "a/b/c.desktop"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("candidates = %q, want %q", got, want)
	}
}

func TestObjectPath(t *testing.T) {
	if got := objectPath("org.example.my-app"); got != "/org/example/my_app" {
		t.Errorf("objectPath = %q", got)
	}
}

// Security audit V-04: a network location of Files and a terminal outside
// the home directory are marked in the plan.
func TestResolveMarksOutside(t *testing.T) {
	w := newWorld()
	nw := win("org.gnome.Nautilus.desktop")
	nw.Locations = []string{"file:///home/u/src", "sftp://host/x"}
	l := Resolve(nw, w.Env())
	if len(l.Warnings) != 1 || !strings.Contains(l.Warnings[0], "sftp://host/x") {
		t.Errorf("nautilus warnings = %q", l.Warnings)
	}
	l = Resolve(termWin(str("/tmp/project")), w.Env())
	if l.Dir != "/tmp/project" || len(l.Warnings) != 1 || !strings.Contains(l.Warnings[0], "outside the home directory") {
		t.Errorf("terminal: dir %q warnings %q", l.Dir, l.Warnings)
	}
}
