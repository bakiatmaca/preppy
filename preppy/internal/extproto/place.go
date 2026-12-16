// SPDX-License-Identifier: GPL-2.0-or-later

package extproto

// D-Bus error names of PlaceWindow (docs/protocol.md §5.1, extension 1.1).
const (
	PlaceErrorPrefix  = "org.gnome.Shell.Extensions.Preppy1.Error."
	errShellChanged   = PlaceErrorPrefix + "ShellChanged"
	errWindowNotFound = PlaceErrorPrefix + "WindowNotFound"
	errNotShown       = PlaceErrorPrefix + "NotShown"
	dbusInvalidArgs   = "org.freedesktop.DBus.Error.InvalidArgs"
)

// MinPlaceWindowMinor is the oldest extension minor version with PlaceWindow
// (docs/protocol.md §4); with an older one the restore opens the apps and
// does not place them (restore FR-308).
const MinPlaceWindowMinor uint32 = 1

// ClassifyPlaceError sorts a PlaceWindow error (docs/protocol.md §5.1, §5.2):
//
//   - fatal is not success when the restore must stop: ShellChanged →
//     ShellRestarted, AccessDenied → CallerRejected (selfExe names the
//     daemon), ServiceUnknown / NameHasNoOwner → ShellNotRunning;
//   - otherwise only this window was not placed (restore FR-307, FR-308) and
//     window is the detail for its result: WindowNotFound, NotShown,
//     InvalidArgs, an extension without PlaceWindow (UnknownMethod …) and any
//     other error.
func ClassifyPlaceError(e CallError, selfExe string) (fatal Result, window string) {
	switch e.Name {
	case errShellChanged:
		return ShellRestartedDuringRestore(), ""
	case dbusAccessDenied:
		return Result{kindCallerRejected, selfExe}, ""
	case dbusServiceUnknown, dbusNameHasNoOwner:
		return Result{kindShellNotRunning, callError(&e)}, ""
	case errWindowNotFound:
		return Result{}, "window closed"
	case errNotShown:
		return Result{}, "window was not shown within 5 s"
	case dbusUnknownMethod, dbusUnknownObject, dbusUnknownInterface:
		return Result{}, "extension has no PlaceWindow: " + callError(&e)
	case dbusInvalidArgs:
		return Result{}, "extension rejected the placement: " + callError(&e)
	}
	return Result{}, "extension call failed: " + callError(&e)
}
