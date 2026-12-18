// SPDX-License-Identifier: GPL-2.0-or-later

// Package restore holds the pure logic of a restore (specs/restore): the plan
// and pre-check (plan.go) and window matching. It uses no bus, clock,
// process start or file system; the daemon passes in what it read.
package restore

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/resolve"
)

// Action is what the restore does with a recorded window (docs/protocol.md
// §3.2 plan "action").
type Action string

const (
	// ActionLaunch: start the application and place its window.
	ActionLaunch Action = "launch"
	// ActionSkip: no start method (FR-302); Launch.Reason says why.
	ActionSkip Action = "skip"
	// ActionAlreadyOpen: a window of the AppID was open before the restore
	// (FR-310); it is neither started nor touched.
	ActionAlreadyOpen Action = "already_open"
)

// State values of the plan record (docs/protocol.md §3.2 "state"), in the
// order they are listed.
const (
	StateMaximized  = "maximized"
	StateFullscreen = "fullscreen"
	StateMinimized  = "minimized"
	StateAbove      = "above"
)

// MaxWorkspace is the highest workspace index a plan places a window on
// (docs/protocol.md §2.6): GNOME's num-workspaces setting allows at most 36
// workspaces. The extension refuses larger indexes.
const MaxWorkspace = 35

// Entry is one recorded window in the plan.
type Entry struct {
	// Window is the recorded window: the executor reads stacking_index,
	// has_focus and minimized from it for the final activation (FR-306).
	Window record.Window
	Action Action
	// Launch is the start method (ActionLaunch) or the skip reason.
	Launch resolve.Launch
	// The placement below is set only for ActionLaunch; otherwise it holds
	// the "absent" values.
	//
	// Monitor is the target connector after FR-303; "" places the window on
	// no monitor and not at a position (Rect is zero then).
	Monitor string
	// Rect is relative to Monitor's top-left corner, scaled (FR-303,
	// FR-306). W = 0 and H = 0: size unknown.
	Rect record.Rect
	// Workspace is the recorded workspace, -1 if unknown or not sent.
	Workspace       int32
	OnAllWorkspaces bool
	// WorkspaceByMonitor: GNOME shows the window on every workspace because
	// Monitor is not the primary monitor (workspaces-only-on-primary);
	// neither workspace nor on_all_workspaces is sent, so that the window
	// does not stay on all workspaces after it is moved to the primary
	// monitor. Workspace is -1 and OnAllWorkspaces false then.
	WorkspaceByMonitor bool
	// State is a subset of the State* values, in their order; never nil.
	State []string
}

// Plan is the restore plan: entries in launch order (FR-305).
type Plan struct {
	Entries []Entry
	// Digest is the recording file's digest: running the plan after the
	// file changed is PlanStale (FR-304).
	Digest [sha256.Size]byte
}

// Open is what BuildPlan knows about the windows open before the restore
// (FR-310).
type Open struct {
	// Windows are the windows of GetWindows.
	Windows []extproto.Window
	// Problem is set when GetWindows could not be used (no extension, an old
	// one, an error): the result name and detail, shown as a warning
	// (FR-308). Windows is ignored then and FR-310 is not checked.
	Problem string
	// Caller is the id of the window in which the restore was asked for
	// (CallerWindow), "" if unknown. It does not count as open
	// (specs/profiles FR-609).
	Caller string
	// ContainerOf is the container a pid runs in (procctx.Container), for
	// the already-open check of toolbox windows (toolbox-apps FR-708); nil:
	// no toolbox window counts as already open.
	ContainerOf func(pid uint32) string
}

// toolboxKey is what makes an open window a window of a recorded toolbox
// window's application (toolbox-apps FR-708).
type toolboxKey struct{ wmClass, container string }

// BuildPlan makes the plan and the pre-check warnings from a loaded
// recording, the start method of each of its windows (resolved[i] is for
// rec.Windows[i]), the monitors now (display.Monitors; nil if unknown) and
// the windows open now:
//
//   - entries in stable_sequence order (FR-305);
//   - a window whose AppID has an open NORMAL window is already_open (FR-310,
//     unless open.Problem is set; open.Caller does not count); a window
//     recorded in a toolbox container is already_open instead when an open
//     NORMAL window has its wm_class and runs in its container
//     (toolbox-apps FR-708); else one without a start method is skip;
//   - a window on a monitor that is not connected now (same connector,
//     vendor, product and serial) goes to the primary monitor; never to a
//     monitor that is not there (FR-303);
//   - the position is made relative to the recorded monitor and scaled by
//     the ratio of the recorded and target monitor sizes; a schema 1
//     recording has no monitor geometry: no scaling, and on another monitor
//     only the size is kept (top-left corner);
//   - with onlyPrimary (org.gnome.mutter workspaces-only-on-primary), a
//     window going to a monitor that is not the primary one gets no
//     workspace and no on_all_workspaces (WorkspaceByMonitor); a window
//     recorded on such a monitor and going to the primary one gets
//     on_all_workspaces false, because the recorded true came from the
//     monitor, not from the user;
//   - a launched window whose .desktop an earlier launched window of the plan
//     already uses gets the .desktop's new-window action when it has one
//     (resolve.Launch.ForNewWindow, FR-302, FR-311), unless it has
//     documents (open-documents FR-502); the application of open.Caller
//     counts as launched, because it already runs (profiles FR-609).
//
// Warnings come in a fixed order: recording, extension, monitors, then per
// window in plan order.
func BuildPlan(rec record.Loaded, resolved []resolve.Launch, current []record.Monitor, open Open, onlyPrimary bool) (Plan, []string) {
	if len(resolved) != len(rec.Windows) {
		panic(fmt.Sprintf("restore: %d launches for %d windows", len(resolved), len(rec.Windows)))
	}
	var warns []string
	if rec.SchemaVersion < 2 {
		warns = append(warns, fmt.Sprintf("Recording schema_version %d: no monitor geometry; positions will not be scaled", rec.SchemaVersion))
	}

	openIDs := map[string]bool{}
	openToolbox := map[toolboxKey]bool{}
	started := map[string]bool{} // desktop ids launched by earlier entries
	if open.Problem != "" {
		warns = append(warns, "Extension unavailable ("+open.Problem+"): already open applications could not be checked, windows may not be placed")
	} else {
		for _, w := range open.Windows {
			id, ok := w.AppID()
			switch {
			case !ok || strings.HasPrefix(id, "window:") || !countsAsOpen(w):
			case open.Caller != "" && w.ID == open.Caller:
				started[id] = true
			default:
				openIDs[id] = true
			}
		}
		// A toolbox entry is already open when a window with its wm_class runs
		// in its container. Both are declared by the window's side (wm_class,
		// .containerenv), so a window can make an entry count as open and not
		// be launched (security audit V-09, accepted: nothing is run).
		for _, w := range open.Windows {
			class, hasClass := w.WMClass()
			pid, hasPID := w.PID()
			if !hasClass || !hasPID || !countsAsOpen(w) || open.ContainerOf == nil || (open.Caller != "" && w.ID == open.Caller) {
				continue
			}
			if c := open.ContainerOf(pid); c != "" {
				openToolbox[toolboxKey{class, c}] = true
			}
		}
	}

	idx := make([]int, len(rec.Windows))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int {
		return cmp.Compare(rec.Windows[a].StableSequence, rec.Windows[b].StableSequence)
	})

	mp := newMonitorPlan(rec.Monitors, current)
	p := Plan{Entries: make([]Entry, 0, len(idx)), Digest: rec.Digest}
	var winWarns []string
	for _, i := range idx {
		w, l := rec.Windows[i], resolved[i]
		e := Entry{Window: w, Launch: l, Workspace: -1, State: []string{}}
		alreadyOpen := w.AppID != nil && openIDs[*w.AppID]
		if w.Container != nil && *w.Container != "" {
			// The toolbox path (toolbox-apps FR-703): the AppID may name a
			// shortcut that windows of other containers map to as well.
			alreadyOpen = w.WMClass != nil && openToolbox[toolboxKey{*w.WMClass, *w.Container}]
		}
		switch {
		case alreadyOpen:
			e.Action = ActionAlreadyOpen
		case l.Method == resolve.MethodNone:
			e.Action = ActionSkip
		default:
			e.Action = ActionLaunch
			// A window with documents starts with the main Exec or Open
			// (open-documents FR-502); it still counts as started.
			if started[l.DesktopID] && len(l.Documents) == 0 {
				if nl, ok := l.ForNewWindow(); ok {
					e.Launch = nl
				}
			}
			started[l.DesktopID] = true
			var placeWarn string
			e.Monitor, e.Rect, placeWarn = mp.place(w)
			var wsWarn string
			if w.Workspace != nil {
				e.Workspace = *w.Workspace
				if e.Workspace > MaxWorkspace {
					// A tampered or broken recording: the extension would
					// append workspaces up to this index (security audit F-04).
					wsWarn = fmt.Sprintf("workspace %d is above the limit %d; the workspace is not restored", e.Workspace, MaxWorkspace)
					e.Workspace = -1
				}
			}
			e.OnAllWorkspaces = w.OnAllWorkspaces
			if onlyPrimary && e.Monitor != "" {
				if e.Monitor != mp.primary.Connector {
					e.WorkspaceByMonitor, e.Workspace, e.OnAllWorkspaces = true, -1, false
				} else if mp.recordedSecondary(w) {
					e.OnAllWorkspaces = false
				}
			}
			e.State = state(w)
			prefix := fmt.Sprintf("#%d %s: ", w.Order, e.Label())
			if wsWarn != "" {
				winWarns = append(winWarns, prefix+wsWarn)
			}
			for _, s := range l.Warnings {
				winWarns = append(winWarns, prefix+s)
			}
			if placeWarn != "" {
				winWarns = append(winWarns, prefix+placeWarn)
			}
		}
		p.Entries = append(p.Entries, e)
	}
	warns = append(warns, mp.warnings()...)
	warns = append(warns, winWarns...)
	return p, warns
}

// state is the plan state of a recorded window. Only a window maximized in
// both directions is "maximized" (docs/protocol.md §2.6).
func state(w record.Window) []string {
	s := []string{}
	both := uint32(extproto.MaximizeHorizontal | extproto.MaximizeVertical)
	if w.MaximizeFlags&both == both {
		s = append(s, StateMaximized)
	}
	if w.Fullscreen {
		s = append(s, StateFullscreen)
	}
	if w.Minimized {
		s = append(s, StateMinimized)
	}
	if w.Above {
		s = append(s, StateAbove)
	}
	return s
}

// Label names e in warnings: its AppID, or "(no AppID)".
func (e Entry) Label() string {
	if id := e.AppID(); id != "" {
		return id
	}
	return "(no AppID)"
}

// AppID is the app_id of e in the plan and result records
// (docs/protocol.md §3.2): the recorded AppID, or for a window on the
// toolbox path the id of the shortcut chosen for it (toolbox-apps FR-705).
// Several containers' windows may share one recorded AppID (StartupWMClass);
// the shortcut tells them apart. "" if none.
func (e Entry) AppID() string {
	if e.Window.Container != nil && *e.Window.Container != "" && e.Launch.DesktopID != "" {
		return e.Launch.DesktopID
	}
	if e.Window.AppID != nil {
		return *e.Window.AppID
	}
	return ""
}

// monitorPlan maps recorded monitors to the monitors now (FR-303) and
// collects the monitor warnings.
type monitorPlan struct {
	recorded []record.Monitor
	// current are the monitors now that have a geometry, by connector.
	current []record.Monitor
	// primary is the target of windows whose monitor is gone; nil if there
	// is no monitor now. primaryGuessed: no monitor is flagged primary.
	primary        *record.Monitor
	primaryGuessed bool
	primaryUsed    bool
	// moved counts the launched windows per recorded monitor that is not
	// connected now, in first-seen order.
	moved      map[record.MonitorID]int
	movedOrder []record.Monitor
	// resized are the connected monitors whose geometry changed.
	resized      map[record.MonitorID]bool
	resizedOrder [][2]record.Monitor
	// unplaced counts launched windows not placed: no monitor now.
	unplaced int
}

func newMonitorPlan(recorded, current []record.Monitor) *monitorPlan {
	mp := &monitorPlan{
		recorded: recorded,
		moved:    map[record.MonitorID]int{},
		resized:  map[record.MonitorID]bool{},
	}
	for _, m := range current {
		if m.Logical != nil {
			mp.current = append(mp.current, m)
		}
	}
	slices.SortStableFunc(mp.current, func(a, b record.Monitor) int { return strings.Compare(a.Connector, b.Connector) })
	for i := range mp.current {
		if mp.current[i].Logical.Primary {
			mp.primary = &mp.current[i]
			break
		}
	}
	if mp.primary == nil && len(mp.current) > 0 {
		mp.primary = &mp.current[0]
		mp.primaryGuessed = true
	}
	return mp
}

// recordedSecondary: the recording says w was on a monitor that was not the
// primary one (false if unknown, as in schema 1).
func (mp *monitorPlan) recordedSecondary(w record.Window) bool {
	if w.Monitor == nil {
		return false
	}
	m := find(mp.recorded, *w.Monitor)
	return m != nil && m.Logical != nil && !m.Logical.Primary
}

// find is the connected monitor with identity id, or nil.
func find(ms []record.Monitor, id record.MonitorID) *record.Monitor {
	for i := range ms {
		if ms[i].MonitorID == id {
			return &ms[i]
		}
	}
	return nil
}

// place is the target connector and relative rect of a launched window, and
// a warning for this window ("" if none).
func (mp *monitorPlan) place(w record.Window) (string, record.Rect, string) {
	if mp.primary == nil {
		mp.unplaced++
		return "", record.Rect{}, ""
	}
	fr := w.FrameRect
	r := record.Rect{}
	if fr.Width > 0 && fr.Height > 0 {
		r.Width, r.Height = fr.Width, fr.Height
	}

	var from record.Monitor // recorded monitor; Logical nil if unknown
	var target *record.Monitor
	if w.Monitor != nil {
		from = record.Monitor{MonitorID: *w.Monitor}
		if m := find(mp.recorded, *w.Monitor); m != nil {
			from = *m
		}
		target = find(mp.current, *w.Monitor)
	}
	if target == nil {
		target = mp.primary
		mp.primaryUsed = true
		if w.Monitor != nil {
			if mp.moved[from.MonitorID] == 0 {
				mp.movedOrder = append(mp.movedOrder, from)
			}
			mp.moved[from.MonitorID]++
		}
	}
	to := target.Logical

	switch {
	case from.Logical != nil:
		fl := from.Logical
		r.X, r.Y = fr.X-fl.X, fr.Y-fl.Y
		if fl.Width != to.Width || fl.Height != to.Height {
			r.X, r.Width = scale(r.X, fl.Width, to.Width), scale(r.Width, fl.Width, to.Width)
			r.Y, r.Height = scale(r.Y, fl.Height, to.Height), scale(r.Height, fl.Height, to.Height)
		}
		if target.MonitorID == from.MonitorID && !mp.resized[from.MonitorID] &&
			(fl.Width != to.Width || fl.Height != to.Height || fl.Scale != to.Scale) {
			mp.resized[from.MonitorID] = true
			mp.resizedOrder = append(mp.resizedOrder, [2]record.Monitor{from, *target})
		}
	case w.Monitor != nil && target.MonitorID == from.MonitorID:
		// No recorded geometry (schema 1): the same monitor is assumed
		// where it is now.
		r.X, r.Y = fr.X-to.X, fr.Y-to.Y
	case w.Monitor == nil:
		return target.Connector, r, fmt.Sprintf("no monitor in the recording; will be put at the top-left corner of the primary monitor (%s)", target.Connector)
	default:
		return target.Connector, r, fmt.Sprintf("no monitor geometry in the recording; will be put at the top-left corner of the primary monitor (%s)", target.Connector)
	}
	return target.Connector, r, ""
}

// warnings are the monitor-level warnings, after all windows were placed.
func (mp *monitorPlan) warnings() []string {
	var out []string
	if mp.unplaced > 0 {
		out = append(out, fmt.Sprintf("Could not read the current monitors: %d window(s) will not get a monitor or position", mp.unplaced))
	}
	if mp.primaryUsed && mp.primaryGuessed {
		out = append(out, fmt.Sprintf("Could not determine the primary monitor; %s will be used", mp.primary.Connector))
	}
	for _, m := range mp.movedOrder {
		what := "is not connected"
		if now := connector(mp.current, m.Connector); now != nil {
			what = "has been replaced by another monitor (" + ident(now.MonitorID) + ")"
		}
		s := fmt.Sprintf("Monitor %s (%s) %s: %d window(s) will be moved to the primary monitor (%s)",
			m.Connector, ident(m.MonitorID), what, mp.moved[m.MonitorID], mp.primary.Connector)
		if m.Logical != nil && (m.Logical.Width != mp.primary.Logical.Width || m.Logical.Height != mp.primary.Logical.Height) {
			s += ", positions will be scaled"
		}
		out = append(out, s)
	}
	for _, p := range mp.resizedOrder {
		a, b := p[0].Logical, p[1].Logical
		s := fmt.Sprintf("Monitor %s: %d×%d (scale %g) → %d×%d (scale %g)",
			p[0].Connector, a.Width, a.Height, a.Scale, b.Width, b.Height, b.Scale)
		if a.Width != b.Width || a.Height != b.Height {
			s += "; positions will be scaled"
		} else {
			s += "; same logical size, positions will not change"
		}
		out = append(out, s)
	}
	return out
}

func connector(ms []record.Monitor, c string) *record.Monitor {
	for i := range ms {
		if ms[i].Connector == c {
			return &ms[i]
		}
	}
	return nil
}

// ident shows a monitor's identity without the connector.
func ident(id record.MonitorID) string {
	var parts []string
	for _, s := range []string{id.Vendor, id.Product, id.Serial} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return "no identity"
	}
	return strings.Join(parts, " ")
}

// scale maps v from a length of from to a length of to, rounded.
func scale(v, from, to int32) int32 {
	if from <= 0 || from == to {
		return v
	}
	return int32(math.Round(float64(v) * float64(to) / float64(from)))
}

// rectWire is the D-Bus (iiii) of the plan record's rect.
type rectWire struct{ X, Y, W, H int32 }

// Records turns the plan into docs/protocol.md §3.2 plan records, in plan
// order.
func (p Plan) Records() []map[string]dbus.Variant {
	out := make([]map[string]dbus.Variant, 0, len(p.Entries))
	for _, e := range p.Entries {
		appID, method, command := e.AppID(), "", ""
		documents := []string{}
		if e.Action == ActionLaunch {
			method, command = string(e.Launch.Method), e.Launch.Command
			documents = append(documents, e.Launch.Documents...)
		}
		reason := ""
		if e.Action == ActionSkip {
			reason = e.Launch.Reason
		}
		out = append(out, map[string]dbus.Variant{
			"order":     dbus.MakeVariant(uint32(e.Window.Order)),
			"app_id":    dbus.MakeVariant(appID),
			"action":    dbus.MakeVariant(string(e.Action)),
			"method":    dbus.MakeVariant(method),
			"command":   dbus.MakeVariant(command),
			"reason":    dbus.MakeVariant(reason),
			"monitor":   dbus.MakeVariant(e.Monitor),
			"rect":      dbus.MakeVariant(rectWire{e.Rect.X, e.Rect.Y, e.Rect.Width, e.Rect.Height}),
			"workspace": dbus.MakeVariant(e.Workspace),
			"state":     dbus.MakeVariant(append([]string{}, e.State...)),
			"documents": dbus.MakeVariant(documents),
		})
	}
	return out
}

// Launches is the number of entries that start an application (the CLI's
// RestoreRun timeout, docs/protocol.md §3.2).
func (p Plan) Launches() int {
	n := 0
	for _, e := range p.Entries {
		if e.Action == ActionLaunch {
			n++
		}
	}
	return n
}
