// SPDX-License-Identifier: GPL-2.0-or-later

// Package record turns the Begin and End snapshots of a recording into the
// recording that is written to disk (specs/record FR-204, FR-205, FR-212).
//
// Normalize is pure: no bus, no clock, no file system. The same input gives
// the same Recording, and json.MarshalIndent of it the same bytes (struct
// fields have a fixed order; encoding/json sorts map keys).
//
// In the JSON form every "absent" value is null; there is no "" or -1 meaning
// "unknown".
package record

import (
	"slices"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/procctx"
)

// Recording is the normalized result of one Begin/End pair.
type Recording struct {
	// Windows are the new NORMAL top-level windows (K10), in opening order
	// (stable_sequence). Never nil.
	Windows []Window `json:"windows"`
	// Monitors is the monitor topology at End (FR-208); nil if unknown.
	Monitors []Monitor `json:"monitors"`
}

// MonitorID identifies a monitor (connector, vendor, product, serial).
type MonitorID struct {
	Connector string `json:"connector"`
	Vendor    string `json:"vendor"`
	Product   string `json:"product"`
	Serial    string `json:"serial"`
}

// Monitor is one monitor of the topology (FR-208, FR-219): its identity and
// where it is in the logical layout.
type Monitor struct {
	MonitorID
	// Logical is nil ("absent") when the monitor is not part of the layout
	// (disabled) or its size is unknown (no current mode).
	Logical *Logical `json:"logical"`
}

// Logical is a monitor's place in the layout (DisplayConfig logical
// monitors, FR-219): position and size in the same logical pixels as
// frame_rect (docs/protocol.md §2.4), scale, transform (0 normal, 1 90°,
// 2 180°, 3 270°, 4–7 the same flipped) and whether it is primary.
type Logical struct {
	X         int32   `json:"x"`
	Y         int32   `json:"y"`
	Width     int32   `json:"width"`
	Height    int32   `json:"height"`
	Scale     float64 `json:"scale"`
	Transform uint32  `json:"transform"`
	Primary   bool    `json:"primary"`
}

// Rect is a frame rectangle in logical pixels, as the extension sent it
// (docs/protocol.md §2.3, FR-113).
type Rect struct {
	X      int32 `json:"x"`
	Y      int32 `json:"y"`
	Width  int32 `json:"width"`
	Height int32 `json:"height"`
}

// Window is one recorded window. The shell-specific window id is not kept:
// it means nothing after a restart (design.md A, Spike 04).
type Window struct {
	// Order is the 1-based opening order.
	Order            int     `json:"order"`
	StableSequence   uint32  `json:"stable_sequence"`
	StackingIndex    uint32  `json:"stacking_index"`
	AppID            *string `json:"app_id"`
	GtkApplicationID *string `json:"gtk_application_id"`
	SandboxedAppID   *string `json:"sandboxed_app_id"`
	ClientType       *string `json:"client_type"`
	// WMClass is the extension's wm_class, kept only when Container is set
	// (toolbox-apps FR-702; security audit F-12); nil otherwise.
	WMClass         *string    `json:"wm_class"`
	FrameRect       Rect       `json:"frame_rect"`
	Monitor         *MonitorID `json:"monitor"`
	Workspace       *int32     `json:"workspace"`
	OnAllWorkspaces bool       `json:"on_all_workspaces"`
	MaximizeFlags   uint32     `json:"maximize_flags"`
	Fullscreen      bool       `json:"fullscreen"`
	Minimized       bool       `json:"minimized"`
	Above           bool       `json:"above"`
	HasFocus        bool       `json:"has_focus"`
	PID             *uint32    `json:"pid"`
	// Container is the container the process runs in (toolbox-apps
	// FR-701); nil if none or unknown.
	Container *string `json:"container"`
	// Process is the /proc context of PID (FR-207); nil if PID is unknown or
	// was not read.
	Process *Process `json:"process"`
	// Locations are the folders of a Nautilus window (FR-218); nil if not a
	// Nautilus window, unknown or ambiguous.
	Locations []string `json:"locations"`
	// LocationsAmbiguous is set on a Nautilus window when the locations
	// could not be matched to it (see AttachLocations).
	LocationsAmbiguous bool `json:"locations_ambiguous"`
}

// Process is the recorded process context (procctx.Process with null for
// "absent"). Only what restore uses or the spec requires is kept (security
// audit P-02, schema 3): exe, comm, cgroup unit, tty, tpgid and the parent
// chain are read but not written.
type Process struct {
	PID            uint32            `json:"pid"`
	StartTime      *uint64           `json:"start_time"`
	Argv           []string          `json:"argv"`
	SerialUnmapped []string          `json:"serial_unmapped"`
	Cwd            *string           `json:"cwd"`
	Env            map[string]string `json:"env"`
	// Terminals are the shells below the process (FR-217); nil if none.
	Terminals []Terminal `json:"terminals"`
	// TerminalsAmbiguous is set when the process has more than one recorded
	// window and more than one terminal: /proc cannot tell which shell
	// belongs to which window (K5).
	TerminalsAmbiguous bool `json:"terminals_ambiguous"`
}

// Terminal is a recorded shell (procctx.Terminal with null for "absent"):
// only its working directory is kept (schema 3; the foreground command line
// is not read at all, security audit P-02).
type Terminal struct {
	ShellPID uint32  `json:"shell_pid"`
	Cwd      *string `json:"cwd"`
}

// kept returns the windows that are recorded: NORMAL, no transient_for (K10),
// not open at Begin and not a window of the preppy GUI (FR-204, gui FR-813),
// ordered by stable_sequence (FR-205).
func kept(beginIDs []string, end []extproto.Window) []extproto.Window {
	begin := make(map[string]bool, len(beginIDs))
	for _, id := range beginIDs {
		begin[id] = true
	}
	var out []extproto.Window
	for _, w := range end {
		if w.WindowType != extproto.WindowTypeNormal || begin[w.ID] || w.PreppyGUI() {
			continue
		}
		if _, ok := w.TransientFor(); ok {
			continue
		}
		out = append(out, w)
	}
	slices.SortStableFunc(out, func(a, b extproto.Window) int {
		return int(int64(a.StableSequence) - int64(b.StableSequence))
	})
	return out
}

// PIDs returns the known pids of the windows that will be recorded, sorted
// and without duplicates: the only pids whose /proc the daemon reads
// (FR-207). nil if there are none.
func PIDs(beginIDs []string, end []extproto.Window) []uint32 {
	var out []uint32
	for _, w := range kept(beginIDs, end) {
		if pid, ok := w.PID(); ok {
			out = append(out, pid)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Normalize builds the Recording from the window ids at Begin, the windows
// at End, the process contexts read for PIDs(beginIDs, end) and the monitor
// topology (nil if unknown). It copies everything it keeps.
func Normalize(beginIDs []string, end []extproto.Window, procs map[uint32]procctx.Process, monitors []Monitor) Recording {
	r := Recording{Windows: []Window{}}
	ws := kept(beginIDs, end)
	perPID := map[uint32]int{}
	for _, w := range ws {
		if pid, ok := w.PID(); ok {
			perPID[pid]++
		}
	}
	for i, w := range ws {
		rw := Window{
			Order:            i + 1,
			StableSequence:   w.StableSequence,
			StackingIndex:    w.StackingIndex,
			AppID:            str(w.AppID()),
			GtkApplicationID: str(w.GtkApplicationID()),
			SandboxedAppID:   str(w.SandboxedAppID()),
			ClientType:       clientType(w.ClientType),
			FrameRect:        Rect{w.FrameRect.X, w.FrameRect.Y, w.FrameRect.W, w.FrameRect.H},
			OnAllWorkspaces:  w.OnAllWorkspaces,
			MaximizeFlags:    uint32(w.MaximizeFlags),
			Fullscreen:       w.Fullscreen,
			Minimized:        w.Minimized,
			Above:            w.Above,
			HasFocus:         w.HasFocus,
		}
		if m, ok := w.Monitor(); ok {
			rm := monitor(m)
			rw.Monitor = &rm
		}
		if ws, ok := w.Workspace(); ok {
			rw.Workspace = &ws
		}
		if pid, ok := w.PID(); ok {
			rw.PID = &pid
			if p, ok := procs[pid]; ok {
				if p.Container != "" {
					rw.Container = nonEmpty(p.Container)
					rw.WMClass = str(w.WMClass())
				}
				if !isPrivate(w, p) {
					rw.Process = process(p)
					rw.Process.TerminalsAmbiguous = perPID[pid] > 1 && len(p.Terminals) > 1
				}
			}
		}
		r.Windows = append(r.Windows, rw)
	}
	if monitors != nil {
		r.Monitors = make([]Monitor, len(monitors))
		for i, m := range monitors {
			r.Monitors[i] = m
			if m.Logical != nil {
				l := *m.Logical
				r.Monitors[i].Logical = &l
			}
		}
	}
	return r
}

func process(p procctx.Process) *Process {
	out := &Process{
		PID:            p.PID,
		Argv:           slices.Clone(p.Argv),
		SerialUnmapped: slices.Clone(p.SerialUnmapped),
		Cwd:            nonEmpty(p.Cwd),
	}
	if p.StartTime != 0 {
		st := p.StartTime
		out.StartTime = &st
	}
	for _, t := range p.Terminals {
		out.Terminals = append(out.Terminals, Terminal{ShellPID: t.ShellPID, Cwd: nonEmpty(t.Cwd)})
	}
	if p.Env != nil {
		out.Env = make(map[string]string, len(p.Env))
		for k, v := range p.Env {
			out.Env[k] = v
		}
	}
	return out
}

func monitor(m extproto.Monitor) MonitorID {
	return MonitorID{Connector: m.Connector, Vendor: m.Vendor, Product: m.Product, Serial: m.Serial}
}

func clientType(c extproto.ClientType) *string {
	switch c {
	case extproto.ClientTypeWayland:
		return nonEmpty("WAYLAND")
	case extproto.ClientTypeX11:
		return nonEmpty("X11")
	}
	return nil
}

// str turns a comma-ok accessor result into a pointer, nil for "absent".
func str(s string, ok bool) *string {
	if !ok {
		return nil
	}
	return &s
}

func nonEmpty(s string) *string { return str(s, s != "") }
