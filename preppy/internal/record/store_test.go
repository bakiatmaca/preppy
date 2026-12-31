// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// FR-213, AC-213c: $XDG_STATE_HOME/preppy/recording.json, else
// ~/.local/state/preppy/recording.json; a relative XDG_STATE_HOME is ignored
// (XDG Base Directory spec). LegacyPath is the old config place.
func TestPath(t *testing.T) {
	cases := []struct {
		env          map[string]string
		want, legacy string
	}{
		{map[string]string{"XDG_STATE_HOME": "/x/st", "XDG_CONFIG_HOME": "/x/cfg", "HOME": "/home/u"},
			"/x/st/preppy/recording.json", "/x/cfg/preppy/recording.json"},
		{map[string]string{"HOME": "/home/u"},
			"/home/u/.local/state/preppy/recording.json", "/home/u/.config/preppy/recording.json"},
		{map[string]string{"XDG_STATE_HOME": "rel/st", "XDG_CONFIG_HOME": "rel/cfg", "HOME": "/home/u"},
			"/home/u/.local/state/preppy/recording.json", "/home/u/.config/preppy/recording.json"},
	}
	for _, c := range cases {
		got, err := Path(env(c.env))
		if err != nil || got != c.want {
			t.Errorf("Path(%v) = %q, %v; want %q", c.env, got, err, c.want)
		}
		got, err = LegacyPath(env(c.env))
		if err != nil || got != c.legacy {
			t.Errorf("LegacyPath(%v) = %q, %v; want %q", c.env, got, err, c.legacy)
		}
	}
	if _, err := Path(env(nil)); err == nil {
		t.Error("Path with neither XDG_STATE_HOME nor HOME: no error")
	}
}

// Security audit P-04: Forget removes the file at both places.
func TestForget(t *testing.T) {
	d := t.TempDir()
	e := env(map[string]string{"XDG_STATE_HOME": d + "/st", "XDG_CONFIG_HOME": d + "/cfg"})
	for _, f := range []func(func(string) string) (string, error){Path, LegacyPath} {
		p, _ := f(e)
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte("{}"), 0o600)
	}
	removed, err := Forget(e)
	if err != nil || len(removed) != 2 {
		t.Fatalf("Forget = %q, %v", removed, err)
	}
	if removed, err := Forget(e); err != nil || removed != nil {
		t.Errorf("second Forget = %q, %v", removed, err)
	}
}

var at = time.Date(2026, 12, 14, 21, 0, 0, 123, time.FixedZone("TRT", 3*3600))

// AC-213a, AC-213d: valid JSON with schema_version and recorded_at first;
// 2-space indent; trailing newline; only recorded_at depends on the time.
func TestEncode(t *testing.T) {
	_, end, procs, mons := loadInput(t, "testdata/filter.input.json")
	r := Normalize([]string{"1", "2"}, end, procs, mons)
	a := Encode(r, at)
	b := Encode(r, at.Add(time.Hour))

	var doc map[string]json.RawMessage
	if err := json.Unmarshal(a, &doc); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if string(doc["schema_version"]) != "4" {
		t.Errorf("schema_version = %s, want 4", doc["schema_version"])
	}
	if string(doc["recorded_at"]) != `"2026-12-14T18:00:00Z"` {
		t.Errorf("recorded_at = %s, want UTC seconds", doc["recorded_at"])
	}
	if !strings.HasPrefix(string(a), "{\n  \"schema_version\": 4,\n  \"recorded_at\": ") {
		t.Errorf("header = %q", strings.SplitN(string(a), "\n", 4)[:3])
	}
	if !bytes.HasSuffix(a, []byte("}\n")) || bytes.HasSuffix(a, []byte("\n\n")) {
		t.Errorf("file does not end with exactly one newline")
	}
	la, lb := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	if len(la) != len(lb) {
		t.Fatalf("line counts differ")
	}
	for i := range la {
		if la[i] != lb[i] && !strings.HasPrefix(strings.TrimSpace(la[i]), `"recorded_at"`) {
			t.Errorf("line %d differs: %q vs %q", i+1, la[i], lb[i])
		}
	}
	if !bytes.Equal(a, Encode(r, at)) {
		t.Error("same input, different bytes")
	}
	// HTML characters are written as is, not as <.
	r.Windows[0].Process.Argv = []string{"a<b>&c"}
	if !bytes.Contains(Encode(r, at), []byte(`"a<b>&c"`)) {
		t.Error("HTML characters escaped")
	}
}

// FR-213: a new recording replaces the previous one; nothing else is left
// in the directory (AC-213c).
func TestWriteReplaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "preppy")
	p := filepath.Join(dir, "recording.json")
	for _, data := range []string{"old\n", "new\n"} {
		if err := Write(p, []byte(data)); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	got, _ := os.ReadFile(p)
	if string(got) != "new\n" {
		t.Errorf("content = %q, want new", got)
	}
	assertOnly(t, dir, "recording.json")
	st, _ := os.Stat(dir)
	if st.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %v, want 0700", st.Mode().Perm())
	}
}

func assertOnly(t *testing.T, dir string, names ...string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range ents {
		got = append(got, e.Name())
	}
	if strings.Join(got, ",") != strings.Join(names, ",") {
		t.Errorf("dir holds %q, want %q", got, names)
	}
}

// failFile fails on Write.
type failFile struct{ f *os.File }

func (f failFile) Write([]byte) (int, error) { return 0, syscall.ENOSPC }
func (f failFile) Sync() error               { return f.f.Sync() }
func (f failFile) Close() error              { return f.f.Close() }
func (f failFile) Name() string              { return f.f.Name() }

// AC-213b: a failure before the rename (write, sync or the rename itself)
// leaves the previous file byte for byte and no temporary file; the error is
// returned with its cause.
func TestWriteFailureKeepsPrevious(t *testing.T) {
	for name, ops := range map[string]fileOps{
		"write": {createTemp: func(dir, pat string) (tempFile, error) {
			f, err := os.CreateTemp(dir, pat)
			return failFile{f}, err
		}},
		"rename": {rename: func(string, string) error { return syscall.EXDEV }},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "recording.json")
			if err := os.WriteFile(p, []byte("previous\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			err := write(p, []byte("next\n"), ops.withDefaults(), writeOpts{})
			if err == nil {
				t.Fatal("no error")
			}
			if !errors.Is(err, syscall.ENOSPC) && !errors.Is(err, syscall.EXDEV) {
				t.Errorf("error %v does not wrap the cause", err)
			}
			got, _ := os.ReadFile(p)
			if string(got) != "previous\n" {
				t.Errorf("previous file changed: %q", got)
			}
			assertOnly(t, dir, "recording.json")
		})
	}
}

// AC-213e at file level: a read-only directory gives an error naming the OS
// cause; the previous file stays.
func TestWriteReadOnlyDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "recording.json")
	os.WriteFile(p, []byte("previous\n"), 0o600)
	os.Chmod(dir, 0o500)
	defer os.Chmod(dir, 0o700)
	err := Write(p, []byte("next\n"))
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("err = %v, want permission error", err)
	}
	if got, _ := os.ReadFile(p); string(got) != "previous\n" {
		t.Errorf("previous file changed: %q", got)
	}
	os.Chmod(dir, 0o700)
	assertOnly(t, dir, "recording.json")
}

// The parent directory cannot be created (a file is in its place).
func TestWriteNoDir(t *testing.T) {
	base := t.TempDir()
	os.WriteFile(filepath.Join(base, "preppy"), nil, 0o600)
	if err := Write(filepath.Join(base, "preppy", "recording.json"), []byte("x")); err == nil {
		t.Fatal("no error")
	}
}

var _ io.Writer = failFile{}

// Security audit V-05: a FIFO or an oversized file is refused, not read.
func TestReadFileRefuses(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(fifo); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("FIFO: err = %v", err)
	}
	big := filepath.Join(dir, "big")
	if err := os.WriteFile(big, make([]byte, MaxFileSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(big); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("big: err = %v", err)
	}
	if _, err := ReadFile(filepath.Join(dir, "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: err = %v", err)
	}
	ok := filepath.Join(dir, "ok")
	os.WriteFile(ok, []byte("{}"), 0o600)
	if data, err := ReadFile(ok); err != nil || string(data) != "{}" {
		t.Errorf("ok: %q, %v", data, err)
	}
}

// Security audit P-04: an existing directory open to others is set to 0700.
func TestWriteRestrictsDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "preppy")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(filepath.Join(dir, FileName), []byte("x")); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(dir)
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %v; want 0700", fi.Mode().Perm())
	}
}

// Security audit F-07: serials are keyed hashes, stable for one key,
// different across keys; empty and already hashed values are kept.
func TestHashSerial(t *testing.T) {
	a, b := HashSerial("0x1234", []byte("k1")), HashSerial("0x1234", []byte("k2"))
	if !strings.HasPrefix(a, SerialHashPrefix) || len(a) != len(SerialHashPrefix)+16 || a == b || strings.Contains(a, "1234") {
		t.Errorf("hashes %q %q", a, b)
	}
	if HashSerial("0x1234", []byte("k1")) != a || HashSerial(a, []byte("k2")) != a || HashSerial("", nil) != "" {
		t.Error("not stable / rehashed / empty changed")
	}
	r := Recording{Monitors: []Monitor{{MonitorID: MonitorID{Serial: "s"}}}, Windows: []Window{{Monitor: &MonitorID{Serial: "s"}}}}
	HashSerials(&r, nil)
	if r.Monitors[0].Serial != HashSerial("s", nil) || r.Windows[0].Monitor.Serial != r.Monitors[0].Serial {
		t.Errorf("HashSerials = %+v", r)
	}
	now := []Monitor{{MonitorID: MonitorID{Serial: "s"}}}
	if h := HashMonitors(now, nil); h[0].Serial != r.Monitors[0].Serial || now[0].Serial != "s" {
		t.Error("HashMonitors wrong or modified its input")
	}
}

// specs/autostart-profile FR-1103, AC-1103: WriteShared never changes the
// mode of an existing directory, writes a 0600 file, leaves no temporary file
// and does not touch the other files of the directory.
func TestWriteSharedKeepsDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "autostart")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.desktop")
	if err := os.WriteFile(other, []byte("[Desktop Entry]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "x.desktop")
	for _, data := range []string{"one\n", "two\n"} {
		if err := WriteShared(p, []byte(data), ".x-*.tmp"); err != nil {
			t.Fatal(err)
		}
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o755 {
		t.Errorf("dir mode = %v; want 0755", fi.Mode().Perm())
	}
	if got, _ := os.ReadFile(p); string(got) != "two\n" {
		t.Errorf("content = %q", got)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v; want 0600", fi.Mode().Perm())
	}
	if got, _ := os.ReadFile(other); string(got) != "[Desktop Entry]\n" {
		t.Errorf("other file changed: %q", got)
	}
	if fi, _ := os.Stat(other); fi.Mode().Perm() != 0o644 {
		t.Errorf("other file mode = %v", fi.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("entries = %v; want x.desktop and other.desktop", entries)
	}
}

func TestWriteSharedCreatesDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "autostart")
	if err := WriteShared(filepath.Join(dir, "x.desktop"), []byte("x"), ".x-*.tmp"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %v; want 0700", fi.Mode().Perm())
	}
}

// The temporary file uses the given pattern, so it never ends in .desktop.
func TestWriteSharedPattern(t *testing.T) {
	dir := t.TempDir()
	var seen string
	ops := fileOps{createTemp: func(d, pattern string) (tempFile, error) {
		seen = pattern
		return os.CreateTemp(d, pattern)
	}}.withDefaults()
	if err := write(filepath.Join(dir, "x.desktop"), []byte("x"), ops, writeOpts{keepDir: true, pattern: ".x-*.tmp"}); err != nil {
		t.Fatal(err)
	}
	if seen != ".x-*.tmp" {
		t.Errorf("pattern = %q", seen)
	}
}
