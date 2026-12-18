// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"context"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/procctx"
	recording "github.com/bakiatmaca/preppy/preppy/internal/record"
)

// RecorderDeps is the outside world of a Recorder. preppyd passes the real
// ones (cmd/preppyd); tests pass fakes.
type RecorderDeps struct {
	// Proc is /proc (procctx.OS()); Dev is /dev (os.DirFS("/dev")).
	Proc, Dev fs.FS
	// Monitors reads the monitor topology (display.Monitors): nil and a
	// warning when it cannot (FR-208).
	Monitors func(context.Context) ([]recording.Monitor, string)
	// Locations reads Nautilus' open folders (filemanager.Locations): nil and
	// a warning when it cannot (FR-218).
	Locations func(context.Context) (map[string][]string, string)
	// Getenv finds the recording file (record.Path).
	Getenv func(string) string
	// Now is the recorded_at time.
	Now func() time.Time
	// Write replaces the recording file atomically (record.Write).
	Write func(path string, data []byte) error
	// SerialKey is the key of the monitor serial hash (record.HashSerial):
	// the machine id.
	SerialKey []byte
}

// StopResult is what a successful Stop reports (RecordStop's out args).
type StopResult struct {
	Path     string
	Windows  int
	Warnings []string
}

// Recorder is the recording state machine (specs/record FR-201…FR-206,
// FR-213b, FR-214, FR-214a). At most one recording is open; it lives only in
// memory, so a new daemon starts with none (FR-214). Calls are serialized.
type Recorder struct {
	checker *Checker
	deps    RecorderDeps

	mu    sync.Mutex
	begin *Snapshot // the open recording; nil when none is open
}

// NewRecorder returns a Recorder with no open recording.
func NewRecorder(checker *Checker, deps RecorderDeps) *Recorder {
	return &Recorder{checker: checker, deps: deps}
}

// Open reports whether a recording is open.
func (r *Recorder) Open() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.begin != nil
}

// Start opens a recording (Start): the extension check, then the window
// ids and the shell identity are kept in memory (FR-201). With a recording
// already open it returns RecordingActive and changes nothing (FR-202).
func (r *Recorder) Start() extproto.Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.begin != nil {
		return extproto.RecordingActive()
	}
	snap, res := r.checker.Begin()
	if res.Name() != "" {
		return res
	}
	r.begin = &snap
	return extproto.Result{}
}

// Cancel closes the open recording without reading windows and without
// writing or removing any file (specs/record FR-220). NoRecording if none is
// open.
func (r *Recorder) Cancel() extproto.Result {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.begin == nil {
		return extproto.NoRecording()
	}
	r.begin = nil
	return extproto.Result{}
}

// Stop finishes the open recording (Stop) and writes the recording file of
// profile (specs/profiles FR-603). An invalid profile name is ProfileInvalid
// and changes nothing.
//
// The recording closes on success and on ShellRestarted (FR-206),
// NothingRecorded (FR-214a) and RecordWriteFailed (FR-213b). Any other
// failure of the End check (extension missing, busy, …) keeps it open: the
// user can fix the cause and run Stop again.
func (r *Recorder) Stop(profile string) (StopResult, extproto.Result) {
	if !recording.ValidProfile(profile) {
		return StopResult{}, extproto.ProfileInvalid(recording.ProfileNameError(profile))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.begin == nil {
		return StopResult{}, extproto.NoRecording()
	}
	begin := *r.begin

	end, res := r.checker.End(begin)
	switch res.Name() {
	case "":
	case "ShellRestarted":
		r.begin = nil
		return StopResult{}, res
	default:
		return StopResult{}, res
	}
	r.begin = nil

	beginIDs := make([]string, len(begin.Windows))
	for i, w := range begin.Windows {
		beginIDs[i] = w.ID
	}
	pids := recording.PIDs(beginIDs, end.Windows)
	if len(recording.Normalize(beginIDs, end.Windows, nil, nil).Windows) == 0 {
		return StopResult{}, extproto.NothingRecorded()
	}

	path, err := recording.ProfilePath(r.deps.Getenv, profile)
	if err != nil {
		return StopResult{}, extproto.RecordWriteFailed(err.Error())
	}

	byID := procctx.ByID(r.deps.Dev)
	procs := make(map[uint32]procctx.Process, len(pids))
	for _, pid := range pids {
		p := procctx.Read(r.deps.Proc, pid, byID)
		p.Terminals = procctx.Terminals(r.deps.Proc, pid, byID)
		procs[pid] = p
	}

	ctx, cancel := context.WithTimeout(context.Background(), r.timeout())
	defer cancel()
	var warnings []string
	monitors, warn := r.deps.Monitors(ctx)
	if warn != "" {
		warnings = append(warnings, warn)
	}

	rec := recording.Normalize(beginIDs, end.Windows, procs, monitors)
	if recording.NeedsLocations(rec) {
		locs, warn := r.deps.Locations(ctx)
		if warn != "" {
			warnings = append(warnings, warn)
		}
		recording.AttachLocations(&rec, end.Windows, end.Version, locs)
		if w := recording.UnmatchedLocationsWarning(recording.UnmatchedLocations(rec)); w != "" {
			warnings = append(warnings, w)
		}
	}

	recording.HashSerials(&rec, r.deps.SerialKey)
	if err := r.deps.Write(path, recording.Encode(rec, r.deps.Now())); err != nil {
		return StopResult{}, extproto.RecordWriteFailed(err.Error())
	}
	// The new file replaces a recording at the old place (before schema 3),
	// so the old one is not left behind in the config directory. The old one
	// is the default profile: writing another profile must keep it.
	if profile == recording.DefaultProfile {
		if legacy, err := recording.LegacyPath(r.deps.Getenv); err == nil && legacy != path {
			os.Remove(legacy)
		}
	}
	return StopResult{Path: path, Windows: len(rec.Windows), Warnings: warnings}, extproto.Result{}
}

func (r *Recorder) timeout() time.Duration {
	if r.checker.Timeout > 0 {
		return r.checker.Timeout
	}
	return DefaultCallTimeout
}
