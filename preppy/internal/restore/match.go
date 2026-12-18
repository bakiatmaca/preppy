// SPDX-License-Identifier: GPL-2.0-or-later

package restore

import (
	"strings"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
)

// MatchAppID is the AppID a new window of e must have (FR-311): the recorded
// app_id, or, when none was recorded, the desktop id Layer 0 started (the
// shell names the window after it). "" if there is none: nothing matches.
func (e Entry) MatchAppID() string {
	if e.Window.AppID != nil && *e.Window.AppID != "" {
		return *e.Window.AppID
	}
	return e.Launch.DesktopID
}

// Match finds the window of a launched entry (FR-311): among the windows of
// a GetWindows reply after the launch, the NORMAL top-level window (K10) whose
// id was not in before (the ids just before the launch), whose app_id is
// appID, with the smallest stable_sequence. pid is not used: with D-Bus
// activation the starter's pid is not the application's. ok is false if
// there is no such window yet; a temporary "window:N" appID never matches.
func Match(before []string, now []extproto.Window, appID string) (w extproto.Window, ok bool) {
	if appID == "" || strings.HasPrefix(appID, "window:") {
		return extproto.Window{}, false
	}
	old := make(map[string]bool, len(before))
	for _, id := range before {
		old[id] = true
	}
	for _, c := range now {
		if old[c.ID] || c.WindowType != extproto.WindowTypeNormal {
			continue
		}
		if _, t := c.TransientFor(); t {
			continue
		}
		if id, has := c.AppID(); !has || id != appID {
			continue
		}
		if !ok || c.StableSequence < w.StableSequence {
			w, ok = c, true
		}
	}
	return w, ok
}

// MatchToolbox finds the window of an entry on the toolbox path
// (toolbox-apps FR-707): like Match, but instead of the AppID the window's
// wm_class must be wmClass and its process must run in container
// (containerOf reads the container of a pid, procctx.Container). ok is false
// if wmClass or container is empty or there is no such window yet.
//
// Both values are declared by the window's own side: the client sets its
// wm_class, and whoever controls the container root writes .containerenv.
// So a window can be taken for the launched one and be placed instead
// (security audit V-09, accepted: it can only move a window; nothing is
// run). The same holds for Match by AppID.
func MatchToolbox(before []string, now []extproto.Window, wmClass, container string, containerOf func(pid uint32) string) (w extproto.Window, ok bool) {
	if wmClass == "" || container == "" || containerOf == nil {
		return extproto.Window{}, false
	}
	old := make(map[string]bool, len(before))
	for _, id := range before {
		old[id] = true
	}
	for _, c := range now {
		if old[c.ID] || c.WindowType != extproto.WindowTypeNormal {
			continue
		}
		if _, t := c.TransientFor(); t {
			continue
		}
		if class, has := c.WMClass(); !has || class != wmClass {
			continue
		}
		if pid, has := c.PID(); !has || containerOf(pid) != container {
			continue
		}
		if !ok || c.StableSequence < w.StableSequence {
			w, ok = c, true
		}
	}
	return w, ok
}

// Find is the window of e in a GetWindows reply after its launch: by
// wm_class and container on the toolbox path (MatchToolbox), otherwise by
// AppID (Match).
func (e Entry) Find(before []string, now []extproto.Window, containerOf func(pid uint32) string) (extproto.Window, bool) {
	if e.Launch.Container != "" {
		wmClass := ""
		if e.Window.WMClass != nil {
			wmClass = *e.Window.WMClass
		}
		return MatchToolbox(before, now, wmClass, e.Launch.Container, containerOf)
	}
	return Match(before, now, e.MatchAppID())
}

// IDs are the window ids of a GetWindows reply: the before set of Match.
func IDs(ws []extproto.Window) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.ID
	}
	return out
}
