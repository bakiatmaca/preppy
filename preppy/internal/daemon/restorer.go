// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/autostart"
	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/launch"
	recording "github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/resolve"
	"github.com/bakiatmaca/preppy/preppy/internal/restore"
	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
)

// Restore timing (specs/restore FR-304, FR-305, FR-306; docs/protocol.md
// §3.2).
const (
	// PlanTTL: a plan older than this is PlanStale.
	PlanTTL = 10 * time.Minute
	// MatchTimeout: how long the window of a launch is waited for.
	MatchTimeout = 20 * time.Second
	// PollInterval: GetWindows while waiting for a window.
	PollInterval = 250 * time.Millisecond
	// SettleDelay: how long after PlaceWindow the result is checked.
	SettleDelay = time.Second
	// NoExtensionGap: without the extension no window can be matched; the
	// launches are this far apart to keep their order.
	NoExtensionGap = time.Second
)

// PlaceShell is what the restore needs from shellclient.Client.
type PlaceShell interface {
	Shell
	PlaceWindow(ctx context.Context, shell extproto.ShellID, id string, placement map[string]dbus.Variant) ([]string, *extproto.CallError)
}

var _ PlaceShell = (*shellclient.Client)(nil)

// RestorerDeps is the outside world of a Restorer.
type RestorerDeps struct {
	// Getenv finds the recording file (record.Path).
	Getenv func(string) string
	// ReadFile reads the recording file (record.ReadFile: regular files
	// up to record.MaxFileSize only).
	ReadFile func(string) ([]byte, error)
	// Resolve is Layer 0 for all windows of a recording, in order
	// (resolve.ResolveAll with the session's Env).
	Resolve func([]recording.Window) []resolve.Launch
	// Monitors reads the monitors now (display.Monitors).
	Monitors func(context.Context) ([]recording.Monitor, string)
	// Launcher starts applications (launch.Starter).
	Launcher launch.Launcher
	// WorkspacesOnlyOnPrimary reads org.gnome.mutter
	// workspaces-only-on-primary (WorkspacesOnlyOnPrimary); nil: false.
	WorkspacesOnlyOnPrimary func(context.Context) (bool, error)
	// Now and Sleep are the clock.
	Now   func() time.Time
	Sleep func(time.Duration)
	// NewID makes a plan id; NewRestorer sets RandomID when nil.
	NewID func() string
	// SerialKey is the key of the monitor serial hash (record.HashSerial).
	SerialKey []byte
	// Parents are the parent processes of a pid, nearest first
	// (procctx.ParentPIDs; specs/profiles FR-609); nil: not known.
	Parents func(pid uint32) []uint32
	// ContainerOf is the container a pid runs in (procctx.Container), for
	// matching windows on the toolbox path (toolbox-apps FR-707); nil:
	// such windows are never matched.
	ContainerOf func(pid uint32) string
	// Write replaces a recording file atomically; NewRestorer sets
	// record.Write when nil.
	Write func(path string, data []byte) error
	// Files excludes the Recorder while a profile is edited
	// (RecorderDeps.Files); NewRestorer sets one when nil.
	Files sync.Locker
	// RecordingOpen reports whether a recording is open (Recorder.Open):
	// then no plan is made (specs/autostart-profile FR-1113); nil: never.
	RecordingOpen func() bool
}

// ErrNoWindow is RemoveWindow for an order that is not in the plan.
var ErrNoWindow = errors.New("no such window in the plan")

// ErrOrder is Reorder for an order that is not one of the plan's windows.
var ErrOrder = errors.New("the order must contain every window of the plan exactly once")

// Restorer runs restores (specs/restore FR-304…FR-311): RestorePlan and
// RestoreRun of docs/protocol.md §3.2. It keeps only the last plan, in
// memory. One Plan or Run at a time; another one meanwhile is RestoreActive.
type Restorer struct {
	checker *Checker
	shell   PlaceShell
	deps    RestorerDeps

	mu     sync.Mutex
	active bool
	last   *storedPlan
}

type storedPlan struct {
	id       string
	at       time.Time
	profile  string
	path     string
	plan     restore.Plan
	monitors []recording.Monitor
}

// NewRestorer returns a Restorer calling shell; checker must use the same
// shell.
func NewRestorer(checker *Checker, shell PlaceShell, deps RestorerDeps) *Restorer {
	if deps.NewID == nil {
		deps.NewID = RandomID
	}
	if deps.ReadFile == nil {
		deps.ReadFile = recording.ReadFile
	}
	if deps.Write == nil {
		deps.Write = recording.Write
	}
	if deps.Files == nil {
		deps.Files = &sync.Mutex{}
	}
	return &Restorer{checker: checker, shell: shell, deps: deps}
}

// RandomID is a 128-bit random hex plan id.
func RandomID() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (r *Restorer) enter() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active {
		return false
	}
	r.active = true
	return true
}

func (r *Restorer) leave() {
	r.mu.Lock()
	r.active = false
	r.mu.Unlock()
}

// Exclusive keeps plans, restores and profile edits out until release is
// called; ok is false while one of them runs (RestoreActive). The Recorder
// uses it while it adds to a profile (specs/profile-edit FR-912).
func (r *Restorer) Exclusive() (release func(), ok bool) {
	if !r.enter() {
		return nil, false
	}
	return r.leave, true
}

func (r *Restorer) ctx() (context.Context, context.CancelFunc) {
	t := r.checker.Timeout
	if t <= 0 {
		t = DefaultCallTimeout
	}
	return context.WithTimeout(context.Background(), t)
}

// fatalInRestore are the extension check results that stop a restore
// (docs/protocol.md §5.2 notes); the others only stop placing (FR-308).
func fatalInRestore(res extproto.Result) bool {
	switch res.Name() {
	case "ShellNotRunning", "CallerRejected", "ShellRestarted":
		return true
	}
	return false
}

// extensionWarning is the FR-308 warning for a check result that is not
// fatal: the result name and message.
func extensionWarning(res extproto.Result) string {
	return res.Name() + ": " + res.Message()
}

func oldExtensionWarning(v uint32) string {
	return fmt.Sprintf("ExtensionIncompatible: extension version %d, PlaceWindow needs at least %d; windows will not be placed", v, extproto.MinPlaceWindowMinor)
}

// Plan reads the recording of profile and makes the plan (RestorePlan;
// FR-301…FR-304, FR-310; specs/profiles FR-604). caller is the pid of the
// process that asks for it, 0 if unknown: the window it runs in does not count
// as open (profiles FR-609). Nothing is started. The plan replaces the
// previous one.
func (r *Restorer) Plan(profile string, caller uint32) (string, restore.Plan, []string, extproto.Result) {
	if !recording.ValidProfile(profile) {
		return "", restore.Plan{}, nil, extproto.ProfileInvalid(recording.ProfileNameError(profile))
	}
	// The windows a restore opens would be recorded as new
	// (specs/autostart-profile FR-1113).
	if r.deps.RecordingOpen != nil && r.deps.RecordingOpen() {
		return "", restore.Plan{}, nil, extproto.RecordingActive()
	}
	if !r.enter() {
		return "", restore.Plan{}, nil, extproto.RestoreActive()
	}
	defer r.leave()

	path, rec, res := loadProfile(r.deps.Getenv, r.deps.ReadFile, profile)
	if res.Name() != "" {
		return "", restore.Plan{}, nil, res
	}

	var warns []string
	snap, res := r.checker.Begin()
	open := restore.Open{Windows: snap.Windows, ContainerOf: r.deps.ContainerOf}
	if caller != 0 && r.deps.Parents != nil {
		open.Caller = restore.CallerWindow(snap.Windows, r.deps.Parents(caller))
	}
	switch {
	case fatalInRestore(res):
		return "", restore.Plan{}, nil, res
	case res.Name() != "":
		open.Problem = extensionWarning(res)
	case snap.Version < extproto.MinPlaceWindowMinor:
		warns = append(warns, oldExtensionWarning(snap.Version))
	}

	ctx, cancel := r.ctx()
	monitors, w := r.deps.Monitors(ctx)
	cancel()
	if w != "" {
		warns = append(warns, w)
	}
	if rec.SchemaVersion >= 3 {
		// The recording has hashed serials (F-07): compare like with like.
		monitors = recording.HashMonitors(monitors, r.deps.SerialKey)
	}

	onlyPrimary := false
	if r.deps.WorkspacesOnlyOnPrimary != nil {
		ctx, cancel := r.ctx()
		v, err := r.deps.WorkspacesOnlyOnPrimary(ctx)
		cancel()
		if err != nil {
			// GNOME's own default for a GNOME session.
			v = true
			warns = append(warns, "Could not read the GNOME setting workspaces-only-on-primary ("+err.Error()+"); assuming workspaces are on the primary monitor only")
		}
		onlyPrimary = v
	}

	resolved := r.deps.Resolve(rec.Windows)
	plan, pw := restore.BuildPlan(rec, resolved, monitors, open, onlyPrimary)
	warns = append(warns, pw...)

	id := r.deps.NewID()
	r.mu.Lock()
	r.last = &storedPlan{id: id, at: r.deps.Now(), profile: profile, path: path, plan: plan, monitors: monitors}
	r.mu.Unlock()
	return id, plan, warns, extproto.Result{}
}

// Run runs the plan with id (RestoreRun; FR-304…FR-311). A plan runs once.
func (r *Restorer) Run(id string) ([]restore.Result, []string, extproto.Result) {
	if !r.enter() {
		return nil, nil, extproto.RestoreActive()
	}
	defer r.leave()

	sp, _, res := r.stored(id)
	if res.Name() != "" {
		return nil, nil, res
	}
	r.forgetPlan()

	run := &runState{r: r, sp: sp}
	snap, res := r.checker.Begin()
	switch {
	case fatalInRestore(res):
		return nil, nil, res
	case res.Name() != "":
		run.warn(extensionWarning(res) + "; windows will not be placed")
		run.noExt = extensionWarning(res)
	case snap.Version < extproto.MinPlaceWindowMinor:
		run.warn(oldExtensionWarning(snap.Version))
		run.noPlace = fmt.Sprintf("extension has no PlaceWindow (version %d)", snap.Version)
	}
	run.shell, run.version = snap.Shell, snap.Version
	return run.all()
}

// stored is the last plan if its id is id and it is not stale, with the
// bytes of its recording file (FR-304).
func (r *Restorer) stored(id string) (*storedPlan, []byte, extproto.Result) {
	r.mu.Lock()
	sp := r.last
	r.mu.Unlock()
	switch {
	case sp == nil || sp.id != id:
		return nil, nil, extproto.PlanStale("unknown plan")
	case r.deps.Now().Sub(sp.at) > PlanTTL:
		return nil, nil, extproto.PlanStale("plan is older than 10 minutes")
	}
	data, err := r.deps.ReadFile(sp.path)
	if err != nil || sha256.Sum256(data) != sp.plan.Digest {
		return nil, nil, extproto.PlanStale("recording file changed after the plan")
	}
	return sp, data, extproto.Result{}
}

func (r *Restorer) forgetPlan() {
	r.mu.Lock()
	r.last = nil
	r.mu.Unlock()
}

// RemoveWindow removes the window order of the plan id from its profile
// (ProfileRemoveWindow; specs/profile-edit FR-902…FR-904). remaining is the
// number of windows left; with 0 the profile was deleted. The plan is stale
// afterwards. err is ErrNoWindow, or why the profile could not be deleted.
func (r *Restorer) RemoveWindow(id string, order uint32) (remaining int, res extproto.Result, err error) {
	if !r.enter() {
		return 0, extproto.RestoreActive(), nil
	}
	defer r.leave()
	r.deps.Files.Lock()
	defer r.deps.Files.Unlock()

	sp, data, res := r.stored(id)
	if res.Name() != "" {
		return 0, res, nil
	}
	rec, err := recording.Load(data)
	if err != nil { // the same bytes were loaded for the plan
		return 0, extproto.RecordingInvalid(err.Error()), nil
	}
	out, ok := recording.RemoveWindow(rec.Recording, int(order))
	if !ok {
		return 0, extproto.Result{}, ErrNoWindow
	}
	if len(out.Windows) == 0 {
		if _, err := recording.ForgetProfile(r.deps.Getenv, sp.profile); err != nil {
			return 0, extproto.Result{}, err
		}
	} else if err := r.deps.Write(sp.path, recording.Encode(out, rec.RecordedAt)); err != nil {
		return 0, extproto.RecordWriteFailed(err.Error()), nil
	}
	r.forgetPlan()
	return len(out.Windows), extproto.Result{}, nil
}

// Reorder changes the launch order of the profile of the plan id
// (ProfileReorder; specs/profile-reorder FR-1005, FR-1007, FR-1009). orders is
// the order of every window of the plan, in the new launch order. The plan is
// stale afterwards. err is ErrOrder.
func (r *Restorer) Reorder(id string, orders []uint32) (extproto.Result, error) {
	if !r.enter() {
		return extproto.RestoreActive(), nil
	}
	defer r.leave()
	r.deps.Files.Lock()
	defer r.deps.Files.Unlock()

	sp, data, res := r.stored(id)
	if res.Name() != "" {
		return res, nil
	}
	rec, err := recording.Load(data)
	if err != nil { // the same bytes were loaded for the plan
		return extproto.RecordingInvalid(err.Error()), nil
	}
	want := make([]int, len(orders))
	for i, o := range orders {
		want[i] = int(o)
	}
	out, ok := recording.Reorder(rec.Recording, want)
	if !ok {
		return extproto.Result{}, ErrOrder
	}
	if err := r.deps.Write(sp.path, recording.Encode(out, rec.RecordedAt)); err != nil {
		return extproto.RecordWriteFailed(err.Error()), nil
	}
	r.forgetPlan()
	return extproto.Result{}, nil
}

// DeleteProfile deletes a profile (ProfileDelete; specs/profile-edit FR-911).
// One that does not exist is not an error. err is why it could not be deleted.
func (r *Restorer) DeleteProfile(profile string) (extproto.Result, error) {
	if !recording.ValidProfile(profile) {
		return extproto.ProfileInvalid(recording.ProfileNameError(profile)), nil
	}
	if !r.enter() {
		return extproto.RestoreActive(), nil
	}
	defer r.leave()
	r.deps.Files.Lock()
	defer r.deps.Files.Unlock()
	if _, err := recording.ForgetProfile(r.deps.Getenv, profile); err != nil {
		return extproto.Result{}, err
	}
	// The autostart profile is gone: autostart is off for good
	// (specs/autostart-profile FR-1104).
	_, err := autostart.ClearFor(r.deps.Getenv, profile)
	return extproto.Result{}, err
}

// AutostartGet returns the autostart profile, "" when off (AutostartGet;
// specs/autostart-profile FR-1101, FR-1105; docs/protocol.md §3.5). If the
// file of its profile does not exist, autostart is turned off and cleared
// names that profile. warnings: an unreadable setting file. It does not wait
// for a restore.
func (r *Restorer) AutostartGet() (profile, cleared string, warnings []string, err error) {
	r.deps.Files.Lock()
	defer r.deps.Files.Unlock()
	if cleared, err = autostart.CheckProfile(r.deps.Getenv); err != nil {
		return "", "", nil, err
	}
	profile, warn, err := autostart.Load(r.deps.Getenv)
	if warn != "" {
		warnings = append(warnings, warn)
	}
	return profile, cleared, warnings, err
}

// AutostartSet turns autostart on for profile, or off for "" (AutostartSet;
// FR-1101…FR-1103). A profile without a file is RecordingMissing; nothing is
// written then. err is why the files could not be written.
func (r *Restorer) AutostartSet(profile string) (extproto.Result, error) {
	if profile != "" && !recording.ValidProfile(profile) {
		return extproto.ProfileInvalid(recording.ProfileNameError(profile)), nil
	}
	if !r.enter() {
		return extproto.RestoreActive(), nil
	}
	defer r.leave()
	r.deps.Files.Lock()
	defer r.deps.Files.Unlock()
	if profile != "" {
		ok, err := autostart.Exists(r.deps.Getenv, profile)
		if err != nil {
			return extproto.Result{}, err
		}
		if !ok {
			path, _ := recording.ProfilePath(r.deps.Getenv, profile)
			if profile != recording.DefaultProfile {
				path = "profile " + profile + ": " + path
			}
			return extproto.RecordingMissing(path), nil
		}
	}
	return extproto.Result{}, autostart.Set(r.deps.Getenv, profile)
}

// loadProfile reads the recording of profile (FR-301): its path and content,
// or RecordingMissing or RecordingInvalid. profile is a valid name.
func loadProfile(getenv func(string) string, readFile func(string) ([]byte, error), profile string) (string, recording.Loaded, extproto.Result) {
	path, err := recording.ProfilePath(getenv, profile)
	if err != nil {
		return "", recording.Loaded{}, extproto.RecordingInvalid(err.Error())
	}
	data, err := readFile(path)
	if errors.Is(err, fs.ErrNotExist) && profile == recording.DefaultProfile {
		// A recording made before schema 3 is in the config directory.
		if legacy, lerr := recording.LegacyPath(getenv); lerr == nil {
			if d, e := readFile(legacy); !errors.Is(e, fs.ErrNotExist) {
				path, data, err = legacy, d, e
			}
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if profile != recording.DefaultProfile {
			path = "profile " + profile + ": " + path
		}
		return "", recording.Loaded{}, extproto.RecordingMissing(path)
	case err != nil:
		return "", recording.Loaded{}, extproto.RecordingInvalid(err.Error())
	}
	rec, err := recording.Load(data)
	if err != nil {
		return "", recording.Loaded{}, extproto.RecordingInvalid(err.Error())
	}
	return path, rec, extproto.Result{}
}

// runState is one RestoreRun.
type runState struct {
	r     *Restorer
	sp    *storedPlan
	shell extproto.ShellID
	// version is the extension's minor version (GetWindows keys).
	version uint32
	// noExt: no GetWindows (no matching, no placing); the detail.
	noExt string
	// noPlace: GetWindows but no PlaceWindow; the detail.
	noPlace string
	warns   []string
	// windowIDs maps result index → matched window id.
	windowIDs map[int]string
}

func (s *runState) warn(w string) { s.warns = append(s.warns, w) }

func (s *runState) all() ([]restore.Result, []string, extproto.Result) {
	entries := s.sp.plan.Entries
	results := make([]restore.Result, len(entries))
	s.windowIDs = map[int]string{}
	for i, e := range entries {
		results[i] = restore.NewResult(e)
		switch e.Action {
		case restore.ActionSkip:
			results[i].Status, results[i].Detail = restore.StatusSkipped, e.Launch.Reason
			continue
		case restore.ActionAlreadyOpen:
			results[i].Status = restore.StatusAlreadyOpen
			continue
		}
		if res := s.one(i, e, &results[i]); res.Name() != "" {
			return nil, nil, res
		}
	}
	if res := s.activate(entries, results); res.Name() != "" {
		return nil, nil, res
	}
	return results, s.warns, extproto.Result{}
}

func prefix(e restore.Entry) string {
	return fmt.Sprintf("#%d %s: ", e.Window.Order, e.Label())
}

// one launches, matches and places entry i. A non-success result stops the
// restore.
func (s *runState) one(i int, e restore.Entry, out *restore.Result) extproto.Result {
	var before []string
	if s.noExt == "" {
		ws, res, _ := s.windows()
		if res.Name() != "" {
			return res
		}
		before = restore.IDs(ws)
	}

	ctx, cancel := s.r.ctx()
	w, err := s.r.deps.Launcher.Launch(ctx, e.Launch)
	cancel()
	if w != "" {
		s.warn(prefix(e) + w)
	}
	if err != nil {
		out.Status, out.Detail = restore.StatusLaunchFailed, err.Error()
		return extproto.Result{}
	}
	if s.noExt != "" {
		out.Status, out.Detail = restore.StatusNotPlaced, s.noExt
		s.r.deps.Sleep(NoExtensionGap)
		return extproto.Result{}
	}

	win, ok, res, detail := s.match(before, e)
	switch {
	case res.Name() != "":
		return res
	case !ok:
		out.Status = restore.StatusNotOpened
		out.Detail = fmt.Sprintf("no window opened within %d s", int(MatchTimeout/time.Second))
		if detail != "" {
			out.Detail += " (" + detail + ")"
		}
		return extproto.Result{}
	}
	s.windowIDs[i] = win.ID
	if s.noPlace != "" {
		out.Status, out.Detail = restore.StatusNotPlaced, s.noPlace
		return extproto.Result{}
	}
	return s.place(win.ID, e, out)
}

// windows is one GetWindows. A non-success result stops the restore (shell
// gone or restarted); detail describes a failure that does not (the call
// may succeed later).
func (s *runState) windows() ([]extproto.Window, extproto.Result, string) {
	ctx, cancel := s.r.ctx()
	defer cancel()
	shell, recs, cerr := s.r.shell.GetWindows(ctx)
	if cerr != nil {
		fatal, detail := extproto.ClassifyPlaceError(*cerr, s.r.checker.selfExe)
		return nil, fatal, detail
	}
	if shell != s.shell {
		return nil, extproto.ShellRestartedDuringRestore(), ""
	}
	ws, err := extproto.ParseWindows(s.version, recs)
	if err != nil {
		return nil, extproto.Result{}, "invalid GetWindows reply: " + err.Error()
	}
	return ws, extproto.Result{}, ""
}

// match polls GetWindows until the entry's window shows up or MatchTimeout
// passes (FR-305, FR-311, toolbox-apps FR-707). detail is the last
// GetWindows failure.
func (s *runState) match(before []string, e restore.Entry) (extproto.Window, bool, extproto.Result, string) {
	deadline := s.r.deps.Now().Add(MatchTimeout)
	var last string
	for {
		ws, res, detail := s.windows()
		if res.Name() != "" {
			return extproto.Window{}, false, res, ""
		}
		if detail != "" {
			last = detail
		} else if w, ok := e.Find(before, ws, s.r.deps.ContainerOf); ok {
			return w, true, extproto.Result{}, ""
		}
		if !s.r.deps.Now().Before(deadline) {
			return extproto.Window{}, false, extproto.Result{}, last
		}
		s.r.deps.Sleep(PollInterval)
	}
}

// rectArg is PlaceWindow's (iiii) rect.
type rectArg struct{ X, Y, W, H int32 }

// placement is the PlaceWindow placement of e (docs/protocol.md §2.6).
func placement(e restore.Entry) map[string]dbus.Variant {
	p := map[string]dbus.Variant{
		"maximized":  dbus.MakeVariant(slices.Contains(e.State, restore.StateMaximized)),
		"fullscreen": dbus.MakeVariant(slices.Contains(e.State, restore.StateFullscreen)),
		"minimized":  dbus.MakeVariant(slices.Contains(e.State, restore.StateMinimized)),
		"above":      dbus.MakeVariant(slices.Contains(e.State, restore.StateAbove)),
	}
	if e.Monitor != "" {
		p["monitor"] = dbus.MakeVariant(e.Monitor)
		p["rect"] = dbus.MakeVariant(rectArg{e.Rect.X, e.Rect.Y, e.Rect.Width, e.Rect.Height})
	}
	// WorkspaceByMonitor: GNOME decides from the monitor (restore.Entry).
	if !e.WorkspaceByMonitor {
		p["on_all_workspaces"] = dbus.MakeVariant(e.OnAllWorkspaces)
	}
	if e.Workspace >= 0 {
		p["workspace"] = dbus.MakeVariant(e.Workspace)
	}
	return p
}

// place calls PlaceWindow, waits SettleDelay and checks the window with
// GetWindows (FR-306).
func (s *runState) place(id string, e restore.Entry, out *restore.Result) extproto.Result {
	ctx, cancel := s.r.ctx()
	notApplied, cerr := s.r.shell.PlaceWindow(ctx, s.shell, id, placement(e))
	cancel()
	if cerr != nil {
		fatal, detail := extproto.ClassifyPlaceError(*cerr, s.r.checker.selfExe)
		if fatal.Name() != "" {
			return fatal
		}
		out.Status, out.Detail = restore.StatusNotPlaced, detail
		return extproto.Result{}
	}

	s.r.deps.Sleep(SettleDelay)
	ws, res, detail := s.windows()
	if res.Name() != "" {
		return res
	}
	var problems []string
	if len(notApplied) > 0 {
		problems = append(problems, "not applied: "+strings.Join(notApplied, ", "))
	}
	if detail != "" {
		problems = append(problems, "could not be checked: "+detail)
	} else {
		i := slices.IndexFunc(ws, func(w extproto.Window) bool { return w.ID == id })
		if i < 0 {
			out.Status, out.Detail = restore.StatusNotPlaced, "window closed"
			return extproto.Result{}
		}
		problems = append(problems, s.differences(ws[i], e)...)
	}
	if len(problems) > 0 {
		out.Status, out.Detail = restore.StatusPartial, strings.Join(problems, "; ")
	} else {
		out.Status = restore.StatusPlaced
	}
	return extproto.Result{}
}

// differences lists what of e's placement does not hold on w.
func (s *runState) differences(w extproto.Window, e restore.Entry) []string {
	var out []string
	state := func(name string, want, got bool) {
		if want != got {
			out = append(out, fmt.Sprintf("%s %t (wanted %t)", name, got, want))
		}
	}
	if e.Monitor != "" {
		if m, _ := w.Monitor(); m.Connector != e.Monitor {
			out = append(out, fmt.Sprintf("monitor %q (wanted %q)", m.Connector, e.Monitor))
		}
	}
	if e.Workspace >= 0 {
		if ws, ok := w.Workspace(); !ok || ws != e.Workspace {
			out = append(out, fmt.Sprintf("workspace %d (wanted %d)", ws, e.Workspace))
		}
	}
	maximized := slices.Contains(e.State, restore.StateMaximized)
	fullscreen := slices.Contains(e.State, restore.StateFullscreen)
	both := extproto.MaximizeHorizontal | extproto.MaximizeVertical
	state("maximized", maximized, w.MaximizeFlags&both == both)
	state("fullscreen", fullscreen, w.Fullscreen)
	state("minimized", slices.Contains(e.State, restore.StateMinimized), w.Minimized)
	state("above", slices.Contains(e.State, restore.StateAbove), w.Above)

	// The rect is checked only when the window is not maximized or
	// fullscreen and the target monitor's origin is known.
	if e.Monitor == "" || maximized || fullscreen {
		return out
	}
	i := slices.IndexFunc(s.sp.monitors, func(m recording.Monitor) bool { return m.Connector == e.Monitor && m.Logical != nil })
	if i < 0 {
		return out
	}
	o := s.sp.monitors[i].Logical
	want := extproto.Rect{X: o.X + e.Rect.X, Y: o.Y + e.Rect.Y, W: e.Rect.Width, H: e.Rect.Height}
	got := w.FrameRect
	if got.X != want.X || got.Y != want.Y || (want.W > 0 && (got.W != want.W || got.H != want.H)) {
		out = append(out, fmt.Sprintf("position %d,%d %d×%d (wanted %d,%d %d×%d)",
			got.X, got.Y, got.W, got.H, want.X, want.Y, want.W, want.H))
	}
	return out
}

// activate raises the placed windows in recorded stacking order, the
// recorded focused window last; recorded minimized windows are left alone
// (FR-306).
func (s *runState) activate(entries []restore.Entry, results []restore.Result) extproto.Result {
	var idx []int
	for i, e := range entries {
		st := results[i].Status
		if (st == restore.StatusPlaced || st == restore.StatusPartial) && !e.Window.Minimized {
			idx = append(idx, i)
		}
	}
	slices.SortStableFunc(idx, func(a, b int) int {
		fa, fb := entries[a].Window.HasFocus, entries[b].Window.HasFocus
		switch {
		case fa != fb && fa:
			return 1
		case fa != fb:
			return -1
		}
		return int(int64(entries[a].Window.StackingIndex) - int64(entries[b].Window.StackingIndex))
	})
	for _, i := range idx {
		ctx, cancel := s.r.ctx()
		_, cerr := s.r.shell.PlaceWindow(ctx, s.shell, s.windowIDs[i], map[string]dbus.Variant{"activate": dbus.MakeVariant(true)})
		cancel()
		if cerr != nil {
			fatal, detail := extproto.ClassifyPlaceError(*cerr, s.r.checker.selfExe)
			if fatal.Name() != "" {
				return fatal
			}
			s.warn(prefix(entries[i]) + "could not be raised: " + detail)
		}
	}
	return extproto.Result{}
}
