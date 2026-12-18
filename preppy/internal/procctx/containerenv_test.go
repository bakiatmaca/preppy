// SPDX-License-Identifier: GPL-2.0-or-later

package procctx

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"
)

// Security audit V-07: through an fs.FS only a regular file of bounded size
// is read.
func TestContainerFSRefuses(t *testing.T) {
	big := "name=\"x\"\n" + strings.Repeat("#", maxContainerEnv)
	cases := map[string]*fstest.MapFile{
		"fifo":      {Data: []byte("name=\"x\"\n"), Mode: fs.ModeNamedPipe},
		"device":    {Data: []byte("name=\"x\"\n"), Mode: fs.ModeDevice | fs.ModeCharDevice},
		"directory": {Mode: fs.ModeDir},
		"too large": {Data: []byte(big)},
	}
	for name, f := range cases {
		m := fstest.MapFS{"100/root/run/.containerenv": f}
		if got := Container(m, 100); got != "" {
			t.Errorf("%s: Container = %q, want \"\"", name, got)
		}
	}
	m := fstest.MapFS{"100/root/run/.containerenv": file("name=\"x\"\n" + strings.Repeat("#", maxContainerEnv-20))}
	if got := Container(m, 100); got != "x" {
		t.Errorf("at the limit: Container = %q, want x", got)
	}
}

// V-07 with the real file system: the file is read below the root only,
// never through a link, and a FIFO does not block.
func TestReadContainerEnvIn(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "host-file")
	if err := os.WriteFile(outside, []byte("name=\"from-host\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	setup := map[string]func(run string) error{
		"fifo": func(run string) error {
			return syscall.Mkfifo(filepath.Join(run, ".containerenv"), 0o600)
		},
		"absolute link": func(run string) error {
			return os.Symlink(outside, filepath.Join(run, ".containerenv"))
		},
		"link to /dev/zero": func(run string) error {
			return os.Symlink("/dev/zero", filepath.Join(run, ".containerenv"))
		},
		"relative link out": func(run string) error {
			rel, err := filepath.Rel(run, outside)
			if err != nil {
				return err
			}
			return os.Symlink(rel, filepath.Join(run, ".containerenv"))
		},
		"run is a link out": func(run string) error {
			if err := os.Remove(run); err != nil {
				return err
			}
			return os.Symlink(filepath.Dir(outside), run)
		},
		"too large": func(run string) error {
			return os.WriteFile(filepath.Join(run, ".containerenv"),
				[]byte("name=\"x\"\n"+strings.Repeat("#", maxContainerEnv)), 0o600)
		},
	}
	for name, f := range setup {
		root := t.TempDir()
		run := filepath.Join(root, "run")
		if err := os.Mkdir(run, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := f(run); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		done := make(chan []byte, 1)
		go func() {
			b, _ := readContainerEnvIn(root)
			done <- b
		}()
		select {
		case b := <-done:
			if b != nil {
				t.Errorf("%s: read %q, want nothing", name, b)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: readContainerEnvIn blocked", name)
		}
	}

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "run"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "run", ".containerenv"), []byte("name=\"dev-vscode\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := readContainerEnvIn(root)
	if err != nil || containerName(b) != "dev-vscode" {
		t.Errorf("regular file: %q, %v", b, err)
	}
}

// OS reads the rest of /proc like os.DirFS and gives Container the safe
// reader.
func TestOS(t *testing.T) {
	p := OS()
	if _, ok := p.(containerEnvReader); !ok {
		t.Fatal("OS() has no containerEnvReader")
	}
	if _, err := fs.ReadFile(p, "self/stat"); err != nil {
		t.Errorf("self/stat: %v", err)
	}
}
