// SPDX-License-Identifier: GPL-2.0-or-later

package extproto

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/godbus/dbus/v5"
)

// MinExtensionMinor is the oldest extension minor version (Preppy1.Version)
// the daemon supports (docs/protocol.md §4).
const MinExtensionMinor uint32 = 0

// CallError is a D-Bus error reply: its error name and message.
type CallError struct {
	Name    string
	Message string
}

// Input is what the daemon saw when calling the extension (docs/protocol.md
// §4, §5.2, §5.3).
type Input struct {
	// Preppy1Err is the error of the Preppy1 call (Properties.Get Version or
	// GetWindows); nil if it succeeded.
	Preppy1Err *CallError
	// Version is Preppy1.Version; meaningful only when Preppy1Err is nil.
	Version uint32
	// ExtInfo is the GetExtensionInfo result for the extension's uuid. It is asked only
	// when Preppy1Err is UnknownMethod, UnknownObject or UnknownInterface.
	ExtInfo map[string]dbus.Variant
	// ExtInfoErr is the error of the GetExtensionInfo call; nil if it
	// succeeded or was not made.
	ExtInfoErr *CallError
	// SelfExe is the daemon's own /proc/self/exe, for the AccessDenied message.
	SelfExe string
}

// ShellID is the (pid, starttime) of a gnome-shell process (GetWindows' shell).
type ShellID struct {
	PID       uint32
	StartTime uint64
}

// D-Bus error names the daemon tells apart (docs/protocol.md §5.1, §5.2).
const (
	dbusUnknownMethod    = "org.freedesktop.DBus.Error.UnknownMethod"
	dbusUnknownObject    = "org.freedesktop.DBus.Error.UnknownObject"
	dbusUnknownInterface = "org.freedesktop.DBus.Error.UnknownInterface"
	dbusAccessDenied     = "org.freedesktop.DBus.Error.AccessDenied"
	dbusServiceUnknown   = "org.freedesktop.DBus.Error.ServiceUnknown"
	dbusNameHasNoOwner   = "org.freedesktop.DBus.Error.NameHasNoOwner"
)

// Extension states of GetExtensionInfo (gnome-shell 51.1
// js/misc/extensionUtils.js L15-L28; docs/protocol.md §5.3).
const (
	stateActive       = 1
	stateInactive     = 2
	stateError        = 3
	stateOutOfDate    = 4
	stateDownloading  = 5
	stateInitialized  = 6
	stateDeactivating = 7
	stateActivating   = 8
	stateUninstalled  = 99
)

// kind is a result of docs/protocol.md §5.2; kindSuccess is the zero value.
type kind int

const (
	kindSuccess kind = iota
	kindExtensionMissing
	kindExtensionIncompatible
	kindCallerRejected
	kindShellRestarted
	kindShellNotRunning
	kindExtensionFailed
	kindExtensionError
	kindExtensionOutOfDate
	kindExtensionBusy

	// CLI → daemon handshake (docs/protocol.md §4 CLI side, §5.2 last rows,
	// FR-110). Produced by the CLI, never sent by the daemon; their names are
	// local and are not D-Bus error names.
	kindDaemonIncompatible
	kindDaemonNotRunning
	kindDaemonFailed

	// Recording (specs/record, docs/protocol.md §5.2): produced by the daemon
	// for RecordStart / RecordStop.
	kindRecordingActive
	kindNoRecording
	kindNothingRecorded
	kindRecordWriteFailed

	// Restore (specs/restore, docs/protocol.md §5.2): produced by the daemon
	// for RestorePlan / RestoreRun.
	kindRecordingMissing
	kindRecordingInvalid
	kindPlanStale
	kindRestoreActive

	// Profiles (specs/profiles, docs/protocol.md §5.2): produced by the daemon
	// for RecordStopProfile / RestorePlanProfile, and by the CLI.
	kindProfileInvalid
)

// results is the one table of result names, CLI exit codes and CLI messages
// (docs/protocol.md §5.2; names and codes final since specs/record FR-215,
// messages only here). A message with %s takes the result's detail.
var results = map[kind]struct {
	name string
	code int
	msg  string
}{
	kindSuccess:               {"", 0, ""},
	kindExtensionMissing:      {"ExtensionMissing", 2, "GNOME extension is not installed or is disabled (%s); install or enable the extension"},
	kindExtensionIncompatible: {"ExtensionIncompatible", 3, "Extension version is incompatible (%s); log out and log back in"},
	kindCallerRejected:        {"CallerRejected", 4, "GNOME extension rejected preppyd's call: daemon path %s is not in the extension's allow list"},
	kindShellRestarted:        {"ShellRestarted", 5, "GNOME Shell restarted; %s"},
	kindShellNotRunning:       {"ShellNotRunning", 6, "GNOME Shell is not running (%s)"},
	kindExtensionFailed:       {"ExtensionFailed", 8, "GNOME extension call failed: %s"},
	kindExtensionError:        {"ExtensionError", 10, "GNOME extension is in an error state: %s"},
	kindExtensionOutOfDate:    {"ExtensionOutOfDate", 11, "Extension does not support this GNOME version; update the extension"},
	kindExtensionBusy:         {"ExtensionBusy", 12, "GNOME extension state is changing (%s); wait and try again"},

	kindDaemonIncompatible: {"DaemonIncompatible", 7, "Daemon and CLI versions are incompatible (%s); bring preppy and preppyd to the same version"},
	kindDaemonNotRunning:   {"DaemonNotRunning", 9, "preppyd is not running (%s)"},
	// Not in §5.2: any other handshake failure (user decision, T-023).
	kindDaemonFailed: {"DaemonFailed", 1, "communication with preppyd failed: %s"},

	kindRecordingActive:   {"RecordingActive", 13, "A recording is already open; run ppsave stop first"},
	kindNoRecording:       {"NoRecording", 14, "No open recording; run ppsave start first"},
	kindNothingRecorded:   {"NothingRecorded", 15, "No new windows; the previous recording was kept"},
	kindRecordWriteFailed: {"RecordWriteFailed", 16, "Could not write the recording: %s; the previous recording was kept"},

	kindRecordingMissing: {"RecordingMissing", 17, "No recording (%s); run ppsave start, then ppsave stop"},
	kindRecordingInvalid: {"RecordingInvalid", 18, "Could not read the recording: %s"},
	kindPlanStale:        {"PlanStale", 19, "Plan is out of date (%s); run pprestore again"},
	kindRestoreActive:    {"RestoreActive", 20, "A restore is already running"},

	kindProfileInvalid: {"ProfileInvalid", 21, "Invalid profile name: %s"},
}

// Details of ShellRestarted: what the restart broke.
const (
	shellRestartedRecord  = "recording is invalid"
	shellRestartedRestore = "restore stopped, the remaining applications were not started"
)

// RecordingMissing is the result of RestorePlan when the recording file does
// not exist; detail is its path (specs/restore FR-301).
func RecordingMissing(path string) Result { return Result{kindRecordingMissing, path} }

// ProfileInvalid is the result for a profile name that is not allowed;
// detail is record.ProfileNameError (specs/profiles FR-601).
func ProfileInvalid(detail string) Result { return Result{kindProfileInvalid, detail} }

// RecordingInvalid is the result of RestorePlan when the recording file cannot
// be read: bad JSON, unsupported schema_version, I/O error (FR-301).
func RecordingInvalid(detail string) Result { return Result{kindRecordingInvalid, detail} }

// PlanStale is the result of RestoreRun for an unknown or expired plan id, or
// when the recording file changed since the plan (FR-304, docs/protocol.md
// §3.2); detail says which.
func PlanStale(detail string) Result { return Result{kindPlanStale, detail} }

// RestoreActive is the result of RestorePlan / RestoreRun while another
// restore runs (FR-308).
func RestoreActive() Result { return Result{kind: kindRestoreActive} }

// ShellRestartedDuringRestore is the result of RestoreRun when PlaceWindow
// says ShellChanged (docs/protocol.md §5.1, §5.2).
func ShellRestartedDuringRestore() Result { return Result{kindShellRestarted, shellRestartedRestore} }

// RecordingActive is the result of RecordStart while a recording is open
// (specs/record FR-202).
func RecordingActive() Result { return Result{kind: kindRecordingActive} }

// NoRecording is the result of RecordStop without an open recording
// (specs/record FR-203, FR-214).
func NoRecording() Result { return Result{kind: kindNoRecording} }

// NothingRecorded is the result of RecordStop when no new window is left
// after filtering (specs/record FR-214a).
func NothingRecorded() Result { return Result{kind: kindNothingRecorded} }

// RecordWriteFailed is the result of RecordStop when the recording file could
// not be written; detail is the operating system error (specs/record FR-213b).
func RecordWriteFailed(detail string) Result { return Result{kindRecordWriteFailed, detail} }

// DaemonIncompatible is the CLI result when preppyd does not publish
// io.github.bakiatmaca.Preppy1 (major version mismatch, FR-110).
func DaemonIncompatible(detail string) Result { return Result{kindDaemonIncompatible, detail} }

// DaemonNotRunning is the CLI result when io.github.bakiatmaca.Preppy has no
// owner on the session bus.
func DaemonNotRunning(detail string) Result { return Result{kindDaemonNotRunning, detail} }

// DaemonFailed is the CLI result for any other handshake failure.
func DaemonFailed(detail string) Result { return Result{kindDaemonFailed, detail} }

// Result is the outcome of a check: success, or one of the results of
// docs/protocol.md §5.2. The zero Result is success.
type Result struct {
	kind   kind
	detail string
}

// Name is the result name of docs/protocol.md §5.2 without the
// io.github.bakiatmaca.Preppy1.Error. prefix (e.g. "ExtensionMissing");
// "" for success.
func (r Result) Name() string { return results[r.kind].name }

// ExitCode is the CLI exit code of docs/protocol.md §5.2; 0 for success.
func (r Result) ExitCode() int { return results[r.kind].code }

// Detail is what fills the %s of the message; it is the body of the D-Bus
// error the daemon returns for this result (docs/protocol.md §3.1).
func (r Result) Detail() string { return r.detail }

// ResultFromName rebuilds a daemon result from its D-Bus error name (without
// the io.github.bakiatmaca.Preppy1.Error. prefix) and detail, so the CLI
// shows the daemon's exit code and message. ok is false for unknown names,
// for success and for the CLI-local Daemon* results.
func ResultFromName(name, detail string) (r Result, ok bool) {
	for k, row := range results {
		switch k {
		case kindSuccess, kindDaemonIncompatible, kindDaemonNotRunning, kindDaemonFailed:
			continue
		}
		if row.name == name {
			return Result{k, detail}, true
		}
	}
	return Result{}, false
}

// Message is the CLI message (docs/protocol.md §5.2); "" for success.
func (r Result) Message() string {
	if r.kind == kindExtensionMissing && r.detail == DetailNotRunning {
		return notRunningMessage
	}
	msg := results[r.kind].msg
	if !strings.Contains(msg, "%s") {
		return msg
	}
	return strings.Replace(msg, "%s", r.detail, 1)
}

// Classify turns what the daemon saw into a result (FR-108, FR-109).
func Classify(in Input) Result { return classify(in, MinExtensionMinor) }

// ClassifyMin is Classify with the minimum minor version as a parameter. The
// daemon passes MinExtensionMinor; its tests pass a higher one so the
// "Version < minimum" path (FR-108, AC-108a) can be tested at daemon level.
func ClassifyMin(in Input, minMinor uint32) Result { return classify(in, minMinor) }

// classify is Classify with the minimum minor version as a parameter, so the
// "Version < minimum" path can be tested while MinExtensionMinor is 0.
func classify(in Input, minMinor uint32) Result {
	if in.Preppy1Err == nil {
		// Preppy1 answered: only Version decides (§4); ExtInfo is not asked.
		if in.Version < minMinor {
			return Result{kindExtensionIncompatible,
				fmt.Sprintf("extension version %d, oldest supported version %d", in.Version, minMinor)}
		}
		return Result{}
	}
	e := in.Preppy1Err
	switch e.Name {
	case dbusUnknownMethod, dbusUnknownObject, dbusUnknownInterface:
		return classifyExtInfo(in)
	case dbusAccessDenied:
		exe := in.SelfExe
		if exe == "" {
			exe = "(unknown)"
		}
		return Result{kindCallerRejected, exe}
	case dbusServiceUnknown, dbusNameHasNoOwner:
		return Result{kindShellNotRunning, e.Name}
	default:
		return Result{kindExtensionFailed, callError(e)}
	}
}

// DetailNotRunning is the ExtensionMissing sub-cause for an extension that is
// enabled but not running (docs/protocol.md §5.3: state INACTIVE or
// INITIALIZED with enabled true, e.g. while the screen is locked). It is the
// detail the daemon sends, so the CLI shows its own message for it.
const DetailNotRunning = "enabled, not running"

// notRunningMessage replaces the ExtensionMissing message for
// DetailNotRunning: "install or enable" is not the action there.
const notRunningMessage = "GNOME extension is enabled but not running now (is the screen locked?); unlock the screen and try again"

// classifyExtInfo tells a, b, f, g and h apart once Preppy1 was found missing
// (docs/protocol.md §5.3). state decides; enabled only splits INACTIVE and
// INITIALIZED into disabled and enabled-but-not-running (same result).
func classifyExtInfo(in Input) Result {
	if q := in.ExtInfoErr; q != nil {
		// The query failed: its data is not used.
		switch q.Name {
		case dbusServiceUnknown, dbusNameHasNoOwner:
			return Result{kindShellNotRunning, q.Name}
		}
		return Result{kindExtensionFailed, fmt.Sprintf("could not read the extension state: GetExtensionInfo: %s; first error: %s",
			callError(q), in.Preppy1Err.Name)}
	}
	v, ok := in.ExtInfo["state"]
	if !ok {
		return Result{kindExtensionMissing, "not installed"}
	}
	s, ok := v.Value().(float64)
	if !ok {
		sig := v.Signature().String()
		if sig == "" {
			sig = "none"
		}
		return Result{kindExtensionFailed, fmt.Sprintf("unknown extension state: state = %v (type %s)", v.Value(), sig)}
	}
	// Exact comparison: a non-integer, NaN or out-of-table value is unknown.
	switch s {
	case stateInactive, stateInitialized:
		if enabled, _ := in.ExtInfo["enabled"].Value().(bool); enabled {
			// Enabled but not running: GNOME Shell disables an extension
			// without unlock-dialog in session-modes while the screen is
			// locked (§5.3; packaging T-415).
			return Result{kindExtensionMissing, DetailNotRunning}
		}
		return Result{kindExtensionMissing, "disabled"}
	case stateUninstalled:
		return Result{kindExtensionMissing, "removed"}
	case stateActive:
		return Result{kindExtensionIncompatible, "extension is enabled but does not export the Preppy1 interface"}
	case stateError:
		text, _ := in.ExtInfo["error"].Value().(string)
		if text == "" {
			text = "(no error text)"
		}
		return Result{kindExtensionError, text}
	case stateOutOfDate:
		return Result{kindExtensionOutOfDate, ""}
	case stateActivating:
		return Result{kindExtensionBusy, "enabling"}
	case stateDeactivating:
		return Result{kindExtensionBusy, "disabling"}
	case stateDownloading:
		return Result{kindExtensionBusy, "downloading"}
	}
	return Result{kindExtensionFailed, "unknown extension state: state = " + strconv.FormatFloat(s, 'g', -1, 64)}
}

// callError formats a D-Bus error as "name: message", or name alone.
func callError(e *CallError) string {
	if e.Message == "" {
		return e.Name
	}
	return e.Name + ": " + e.Message
}

// CompareShell compares the shell identities of Begin and End: a different
// (pid, starttime) means the shell restarted (FR-109 d).
func CompareShell(begin, end ShellID) Result {
	if begin != end {
		return Result{kindShellRestarted, shellRestartedRecord}
	}
	return Result{}
}
