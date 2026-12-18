// SPDX-License-Identifier: GPL-2.0-or-later

package resolve

import (
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
)

func TestDocuments(t *testing.T) {
	root := fstest.MapFS{
		"home/u/doc.pdf":     {Data: []byte("x")},
		"tmp/b.pdf":          {Data: []byte("x")},
		"home/u/a.txt":       {Data: []byte("x")},
		"home/u/-file.txt":   {Data: []byte("x")},
		"home/u/dir/f.txt":   {Data: []byte("x")},
		"home/u/sub/.keep":   {Data: []byte("x")},
		"opt/x.jar":          {Data: []byte("x")},
		"home/u/run/k.txt":   {Data: []byte("x")},
		"home/u/new-window":  {Data: []byte("x")},
		"home/u/%literal.md": {Data: []byte("x")},
	}
	tests := []struct {
		name     string
		exec     string
		argv     []string
		cwd      string
		wantDocs []string
		wantNote string
	}{
		{
			name:     "AC-501",
			exec:     "evince %U",
			argv:     []string{"evince", "--page-label=3", "doc.pdf", "/tmp/b.pdf"},
			cwd:      "/home/u",
			wantDocs: []string{"/home/u/doc.pdf", "/tmp/b.pdf"},
		},
		{
			name:     "AC-501b fixed words",
			exec:     "java -jar /opt/x.jar %f",
			argv:     []string{"java", "-jar", "/opt/x.jar", "a.txt"},
			cwd:      "/home/u",
			wantDocs: []string{"/home/u/a.txt"},
		},
		{
			name:     "AC-501b interpreter",
			exec:     "x %F",
			argv:     []string{"/usr/bin/python3", "/usr/bin/x", "a.txt"},
			cwd:      "/home/u",
			wantDocs: []string{"/home/u/a.txt"},
		},
		{
			name:     "AC-501c",
			exec:     "app %F",
			argv:     []string{"app", "***", "/run/user/1000/doc/ab/f.txt", "800x600", "--", "-file.txt"},
			cwd:      "/home/u",
			wantDocs: []string{"/home/u/-file.txt"},
		},
		{
			name:     "AC-501d flatpak run",
			exec:     "flatpak run org.x.App %U",
			argv:     []string{"/app/bin/x", "/home/u/a.txt"},
			cwd:      "/home/u",
			wantNote: noteArgvMismatch,
		},
		{
			name: "no argv: no note (FR-505)",
			exec: "app %U",
			cwd:  "/home/u",
		},
		{
			name:     "URI kept as is, absolute path even if missing",
			exec:     "app %U",
			argv:     []string{"/usr/bin/app", "https://x/y", "file:///home/u/a.txt", "/tmp/missing.pdf", "/tmp/../tmp/b.pdf"},
			cwd:      "/home/u",
			wantDocs: []string{"https://x/y", "file:///home/u/a.txt", "/tmp/missing.pdf", "/tmp/b.pdf"},
		},
		{
			name:     "relative directory is a document",
			exec:     "app %U",
			argv:     []string{"app", "sub", "dir/f.txt", "nope"},
			cwd:      "/home/u",
			wantDocs: []string{"/home/u/sub", "/home/u/dir/f.txt"},
		},
		{
			name: "relative without cwd is dropped",
			exec: "app %U",
			argv: []string{"app", "a.txt"},
		},
		{
			name:     "masked inside an argument, portal root",
			exec:     "app %U",
			argv:     []string{"app", "pass***word", "/run/user/1000/doc", "/home/u/run/k.txt"},
			cwd:      "/home/u",
			wantDocs: []string{"/home/u/run/k.txt"},
		},
		{
			name:     "fixed word removed once, in order",
			exec:     "app new-window %U",
			argv:     []string{"app", "new-window", "new-window"},
			cwd:      "/home/u",
			wantDocs: []string{"/home/u/new-window"},
		},
		{
			name:     "%% is a literal fixed word",
			exec:     "app %%literal.md %U",
			argv:     []string{"app", "%literal.md", "/tmp/b.pdf"},
			cwd:      "/home/u",
			wantDocs: []string{"/tmp/b.pdf"},
		},
		{
			name:     "options after the program dropped, after -- kept",
			exec:     "app %F",
			argv:     []string{"app", "-x", "--", "--", "/tmp/b.pdf"},
			cwd:      "/home/u",
			wantDocs: []string{"/tmp/b.pdf"},
		},
		{
			name:     "invalid Exec",
			exec:     `app "x`,
			argv:     []string{"app", "/tmp/b.pdf"},
			wantNote: noteArgvMismatch,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docs, note := documents(tt.exec, tt.argv, tt.cwd, root)
			if !reflect.DeepEqual(docs, tt.wantDocs) {
				t.Errorf("docs = %q, want %q", docs, tt.wantDocs)
			}
			if note != tt.wantNote {
				t.Errorf("note = %q, want %q", note, tt.wantNote)
			}
		})
	}
}

func docWorld() *world {
	w := newWorld()
	for id, exec := range map[string]string{
		"org.x.Evince":  "evince %U",
		"org.x.FileU":   "app %u",
		"org.x.FileF":   "app %f",
		"org.x.FilesF":  "app --flag %F",
		"org.x.NoCode":  "app",
		"org.x.Loupe":   "loupe %U\nDBusActivatable=true",
		"org.x.Flatpak": "flatpak run org.x.App %U",
	} {
		w.fs["usr/share/applications/"+id+".desktop"] = &fstest.MapFile{Data: []byte("[Desktop Entry]\nName=X\nType=Application\nExec=" + exec + "\n")}
	}
	for _, f := range []string{"home/u/doc.pdf", "tmp/b.pdf", "home/u/a b.txt", "home/u/a.txt", "home/u/b.txt", "tmp/present.pdf"} {
		w.fs[f] = &fstest.MapFile{Data: []byte("x")}
	}
	w.path["flatpak"] = true
	return w
}

func withArgv(appID, cwd string, argv ...string) record.Window {
	w := win(appID)
	w.Process = &record.Process{PID: 10, Argv: argv}
	if cwd != "" {
		w.Process.Cwd = str(cwd)
	}
	return w
}

func TestResolveDocuments(t *testing.T) {
	env := docWorld().Env()
	tests := []struct {
		name      string
		w         record.Window
		wantArgv  []string
		wantURIs  []string
		wantDocs  []string
		wantWarns []string
		wantCmd   string
	}{
		{
			name:     "AC-502 %U: one launch with all documents",
			w:        withArgv("org.x.Evince.desktop", "/home/u", "evince", "--page-label=3", "doc.pdf", "/tmp/b.pdf"),
			wantArgv: []string{"evince", "file:///home/u/doc.pdf", "file:///tmp/b.pdf"},
			wantDocs: []string{"/home/u/doc.pdf", "/tmp/b.pdf"},
			wantCmd:  "evince file:///home/u/doc.pdf file:///tmp/b.pdf",
		},
		{
			name:     "AC-502b %u: path as percent-encoded file URI",
			w:        withArgv("org.x.FileU.desktop", "/home/u", "app", "/home/u/a b.txt"),
			wantArgv: []string{"app", "file:///home/u/a%20b.txt"},
			wantDocs: []string{"/home/u/a b.txt"},
		},
		{
			name:      "AC-502b %f: non-local URI not given",
			w:         withArgv("org.x.FileF.desktop", "/home/u", "app", "https://x/y"),
			wantArgv:  []string{"app"},
			wantWarns: []string{"non-local URI will not be passed (Exec %f takes local files): https://x/y"},
		},
		{
			name:     "%F: file URI becomes a path, fixed words kept",
			w:        withArgv("org.x.FilesF.desktop", "/home/u", "app", "--flag", "file:///home/u/a%20b.txt", "a.txt"),
			wantArgv: []string{"app", "--flag", "/home/u/a b.txt", "/home/u/a.txt"},
			wantDocs: []string{"/home/u/a b.txt", "/home/u/a.txt"},
		},
		{
			name:      "AC-502c no field code",
			w:         withArgv("org.x.NoCode.desktop", "/home/u", "app", "a.txt"),
			wantArgv:  []string{"app"},
			wantWarns: []string{"application takes no documents (no %f %F %u %U in Exec); will open without documents: /home/u/a.txt"},
		},
		{
			name:     "AC-502d D-Bus: Open URIs",
			w:        withArgv("org.x.Loupe.desktop", "/home/u", "loupe", "/home/u/a.txt"),
			wantURIs: []string{"file:///home/u/a.txt"},
			wantDocs: []string{"/home/u/a.txt"},
			wantCmd:  "D-Bus Open: org.x.Loupe file:///home/u/a.txt",
		},
		{
			name:      "AC-502f %f with two documents: the first one",
			w:         withArgv("org.x.FileF.desktop", "/home/u", "app", "/home/u/a.txt", "/home/u/b.txt"),
			wantArgv:  []string{"app", "/home/u/a.txt"},
			wantDocs:  []string{"/home/u/a.txt"},
			wantWarns: []string{"application takes a single document (Exec %f); not passed: /home/u/b.txt"},
		},
		{
			name:      "AC-503 a missing document is dropped",
			w:         withArgv("org.x.FilesF.desktop", "/home/u", "app", "/tmp/present.pdf", "/tmp/missing.pdf"),
			wantArgv:  []string{"app", "--flag", "/tmp/present.pdf"},
			wantDocs:  []string{"/tmp/present.pdf"},
			wantWarns: []string{"document missing: /tmp/missing.pdf; will open without it"},
		},
		{
			name:      "AC-503 all documents missing",
			w:         withArgv("org.x.FilesF.desktop", "/home/u", "app", "/tmp/missing.pdf"),
			wantArgv:  []string{"app", "--flag"},
			wantWarns: []string{"document missing: /tmp/missing.pdf; will open without it"},
		},
		{
			name:      "AC-501d flatpak run: no documents, note",
			w:         withArgv("org.x.Flatpak.desktop", "/home/u", "/app/bin/x", "/home/u/a.txt"),
			wantArgv:  []string{"flatpak", "run", "org.x.App"},
			wantWarns: []string{noteArgvMismatch},
		},
		{
			name:      "V-04 %U: a network document is marked",
			w:         withArgv("org.x.Evince.desktop", "/home/u", "evince", "smb://host/share/x.pdf"),
			wantArgv:  []string{"evince", "smb://host/share/x.pdf"},
			wantDocs:  []string{"smb://host/share/x.pdf"},
			wantWarns: []string{"network document, the application will connect to it: smb://host/share/x.pdf"},
		},
		{
			name:     "FR-505 no argv: as before",
			w:        win("org.x.Evince.desktop"),
			wantArgv: []string{"evince"},
			wantCmd:  "evince",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := Resolve(tt.w, env)
			if l.Method == MethodNone {
				t.Fatalf("skipped: %s", l.Reason)
			}
			if !reflect.DeepEqual(l.Argv, tt.wantArgv) {
				t.Errorf("Argv = %q, want %q", l.Argv, tt.wantArgv)
			}
			if !reflect.DeepEqual(l.URIs, tt.wantURIs) {
				t.Errorf("URIs = %q, want %q", l.URIs, tt.wantURIs)
			}
			if !reflect.DeepEqual(l.Documents, tt.wantDocs) {
				t.Errorf("Documents = %q, want %q", l.Documents, tt.wantDocs)
			}
			if !reflect.DeepEqual(l.Warnings, tt.wantWarns) {
				t.Errorf("Warnings = %q, want %q", l.Warnings, tt.wantWarns)
			}
			if tt.wantCmd != "" && l.Command != tt.wantCmd {
				t.Errorf("Command = %q, want %q", l.Command, tt.wantCmd)
			}
		})
	}
}

// A GNOME Web (Epiphany) web app has single quotes in Exec: they are not part
// of the arguments, and the fixed URL is not a document.
func TestResolveWebApp(t *testing.T) {
	const id = "org.gnome.Epiphany.WebApp_c58"
	profile := "--profile=/home/u/.local/share/" + id
	w := newWorld()
	w.fs["home/u/.local/share/applications/"+id+".desktop"] = &fstest.MapFile{Data: []byte(
		"[Desktop Entry]\nType=Application\nName=Excalidraw\n" +
			"Exec=epiphany --application-mode --profile='/home/u/.local/share/" + id + "' 'https://excalidraw.com/'\n")}
	l := Resolve(withArgv(id+".desktop", "/home/u",
		"/usr/bin/epiphany", "--application-mode", profile, "https://excalidraw.com/"), w.Env())
	want := []string{"epiphany", "--application-mode", profile, "https://excalidraw.com/"}
	if l.Method != MethodExec || !reflect.DeepEqual(l.Argv, want) {
		t.Errorf("Method, Argv = %q, %q; want exec, %q", l.Method, l.Argv, want)
	}
	if len(l.Documents) != 0 || len(l.Warnings) != 0 {
		t.Errorf("Documents, Warnings = %q, %q; want none", l.Documents, l.Warnings)
	}
}

// FR-505: terminal and Nautilus windows ignore the argv.
func TestResolveDocumentsTerminalNautilus(t *testing.T) {
	env := docWorld().Env()
	tw := withArgv("org.gnome.Ptyxis.desktop", "/home/u", "ptyxis", "/home/u/a.txt")
	tw.Process.Terminals = []record.Terminal{{ShellPID: 20, Cwd: str("/home/u/src")}}
	if l := Resolve(tw, env); l.Documents != nil || len(l.Warnings) != 0 || l.Method != MethodTerminal {
		t.Errorf("terminal: %+v", l)
	}
	nw := withArgv("org.gnome.Nautilus.desktop", "/home/u", "nautilus", "/home/u/a.txt")
	nw.Locations = []string{"file:///home/u"}
	if l := Resolve(nw, env); l.Documents != nil || l.URIs != nil || l.Method != MethodNautilus {
		t.Errorf("nautilus: %+v", l)
	}
	// Without locations (restore FR-302a): the normal start, still no
	// documents from the argv of the Files process.
	nw.Locations, nw.LocationsAmbiguous = nil, true
	if l := Resolve(nw, env); l.Documents != nil || l.URIs != nil || l.Method != MethodDBus {
		t.Errorf("nautilus without locations: %+v", l)
	}
}

// K-D4: a non-local URI is shown as it is.
func TestResolveDocumentsRemoteURI(t *testing.T) {
	l := Resolve(withArgv("org.x.Evince.desktop", "/home/u", "evince", "sftp://h/f.pdf", "/tmp/b.pdf"), docWorld().Env())
	if want := []string{"sftp://h/f.pdf", "/tmp/b.pdf"}; !reflect.DeepEqual(l.Documents, want) {
		t.Errorf("Documents = %q, want %q", l.Documents, want)
	}
	if want := []string{"evince", "sftp://h/f.pdf", "file:///tmp/b.pdf"}; !reflect.DeepEqual(l.Argv, want) {
		t.Errorf("Argv = %q, want %q", l.Argv, want)
	}
}
