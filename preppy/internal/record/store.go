// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// SchemaVersion is the version of the recording file format (FR-213). A
// reader that does not know a version refuses the file (restore FR-301).
// 1: first format. 2: monitors carry "logical" (FR-219). 3: no wm_class,
// exe, comm, cgroup_unit, tty, tpgid, parents or terminal foreground; monitor
// serials are keyed hashes (security audit P-02, F-07, F-12). 4: windows
// carry container, and wm_class only when container is set
// (specs/toolbox-apps FR-701, FR-702).
const SchemaVersion = 4

// FileName is the recording file in the preppy state directory.
const FileName = "recording.json"

// file is the on-disk form: the header fields first, then the Recording.
type file struct {
	SchemaVersion int       `json:"schema_version"`
	RecordedAt    string    `json:"recorded_at"`
	Windows       []Window  `json:"windows"`
	Monitors      []Monitor `json:"monitors"`
}

// Path returns $XDG_STATE_HOME/preppy/recording.json, or
// $HOME/.local/state/preppy/recording.json when XDG_STATE_HOME is unset,
// empty or relative (XDG Base Directory spec). The recording is machine
// state, not configuration: config directories are often synced or
// committed (security audit P-04). getenv is os.Getenv in the daemon.
func Path(getenv func(string) string) (string, error) {
	return xdgPath(getenv, "XDG_STATE_HOME", ".local/state")
}

// LegacyPath is where recordings were written before schema 3:
// $XDG_CONFIG_HOME/preppy/recording.json (default ~/.config). Restore still
// reads it when Path has no file; the next recording removes it.
func LegacyPath(getenv func(string) string) (string, error) {
	return xdgPath(getenv, "XDG_CONFIG_HOME", ".config")
}

func xdgPath(getenv func(string) string, key, def string) (string, error) {
	base := getenv(key)
	if !filepath.IsAbs(base) {
		home := getenv("HOME")
		if !filepath.IsAbs(home) {
			return "", fmt.Errorf("neither %s nor HOME is an absolute path", key)
		}
		base = filepath.Join(home, def)
	}
	return filepath.Join(base, "preppy", FileName), nil
}

// Forget removes the recording file at Path and at LegacyPath (ppsave
// forget). removed lists the files that existed and were removed.
func Forget(getenv func(string) string) (removed []string, err error) {
	for _, f := range []func(func(string) string) (string, error){Path, LegacyPath} {
		p, err := f(getenv)
		if err != nil {
			return removed, err
		}
		switch err := os.Remove(p); {
		case err == nil:
			removed = append(removed, p)
		case !errors.Is(err, fs.ErrNotExist):
			return removed, err
		}
	}
	return removed, nil
}

// MaxFileSize is the largest recording file ReadFile accepts. A real
// recording is a few KiB per window; the limit only stops a huge or
// endless file from being read into memory (security audit V-05).
const MaxFileSize = 4 << 20

// ReadFile reads the recording file at path. It refuses anything that is
// not a regular file (a FIFO would block the restorer forever) and files
// larger than MaxFileSize. A missing file is an error that wraps
// fs.ErrNotExist.
func ReadFile(path string) ([]byte, error) {
	// O_NONBLOCK: opening a FIFO must not wait for a writer.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	if fi.Size() > MaxFileSize {
		return nil, fmt.Errorf("%s: larger than %d bytes", path, MaxFileSize)
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("%s: larger than %d bytes", path, MaxFileSize)
	}
	return data, nil
}

// Encode returns the file bytes (FR-213a): 2-space indent, fixed key order,
// UTF-8 without HTML escaping, one trailing newline. recorded_at is the only
// time-dependent field: at in UTC, whole seconds, RFC 3339.
func Encode(r Recording, at time.Time) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	err := enc.Encode(file{
		SchemaVersion: SchemaVersion,
		RecordedAt:    at.UTC().Truncate(time.Second).Format(time.RFC3339),
		Windows:       r.Windows,
		Monitors:      r.Monitors,
	})
	if err != nil {
		// Only plain values are encoded: an error is a programming error.
		panic(fmt.Sprintf("record: encode: %v", err))
	}
	return buf.Bytes()
}

// tempFile is the part of *os.File that write uses.
type tempFile interface {
	Write([]byte) (int, error)
	Sync() error
	Close() error
	Name() string
}

// fileOps are the file system calls of write; tests replace some of them to
// inject failures (AC-213b).
type fileOps struct {
	mkdirAll   func(string, os.FileMode) error
	createTemp func(dir, pattern string) (tempFile, error)
	rename     func(oldpath, newpath string) error
	remove     func(string) error
}

func (o fileOps) withDefaults() fileOps {
	if o.mkdirAll == nil {
		o.mkdirAll = os.MkdirAll
	}
	if o.createTemp == nil {
		o.createTemp = func(dir, pattern string) (tempFile, error) { return os.CreateTemp(dir, pattern) }
	}
	if o.rename == nil {
		o.rename = os.Rename
	}
	if o.remove == nil {
		o.remove = os.Remove
	}
	return o
}

// Write replaces the file at path with data atomically (FR-213): a temporary
// file in the same directory is written, synced and renamed over path. On
// any failure the previous file is unchanged and the temporary file is
// removed (FR-213b); the error wraps the OS error. The directory is created
// with mode 0700 if missing; the file has mode 0600.
func Write(path string, data []byte) error {
	return write(path, data, fileOps{}.withDefaults(), writeOpts{})
}

// WriteShared is Write for a file in a directory that other programs own,
// such as ~/.config/autostart (specs/autostart-profile FR-1103): the
// directory is created with mode 0700 if missing, but the mode of an
// existing directory is never changed. pattern names the temporary file
// (os.CreateTemp); it must not match the files that others read from the
// directory, so that a half-written file is never read.
func WriteShared(path string, data []byte, pattern string) error {
	return write(path, data, fileOps{}.withDefaults(), writeOpts{keepDir: true, pattern: pattern})
}

// writeOpts are the differences between Write and WriteShared.
type writeOpts struct {
	keepDir bool   // do not restrict an existing directory
	pattern string // temporary file pattern; "" is the recording's
}

func write(path string, data []byte, ops fileOps, opts writeOpts) (err error) {
	dir := filepath.Dir(path)
	if err := ops.mkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	if !opts.keepDir {
		restrictDir(dir)
	}
	pattern := opts.pattern
	if pattern == "" {
		pattern = ".recording-*.tmp"
	}
	f, err := ops.createTemp(dir, pattern)
	if err != nil {
		return fmt.Errorf("create temporary file in %s: %w", dir, err)
	}
	tmp := f.Name()
	closed := false
	defer func() {
		if err != nil {
			if !closed {
				f.Close()
			}
			ops.remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", tmp, err)
	}
	closed = true
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmp, err)
	}
	if err := ops.rename(tmp, path); err != nil {
		return fmt.Errorf("rename to %s: %w", path, err)
	}
	// Make the rename durable; a failure here does not undo the write.
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

// restrictDir sets dir to mode 0700 if it is a directory of this user that
// others can read or enter. MkdirAll applies 0700 only to a directory it
// creates; an existing ~/.config/preppy may be 0755 (security audit P-04).
// It is best effort: a failure does not stop the write, the file itself is
// 0600.
func restrictDir(dir string) {
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm()&0o077 == 0 {
		return
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		return
	}
	_ = os.Chmod(dir, 0o700)
}
