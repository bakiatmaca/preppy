// SPDX-License-Identifier: GPL-2.0-or-later

// Package extproto holds the pure validation logic for the extension protocol
// (docs/protocol.md): window records from GetWindows, version compatibility and
// FR-109 classification. It uses no bus, clock or file system.
package extproto

import (
	"errors"
	"fmt"
	"slices"

	"github.com/godbus/dbus/v5"
)

// Sentinel errors of ParseWindows (docs/protocol.md §2.3). Returned errors wrap
// one of them and name the key and, when known, the record's id.
var (
	// ErrMissingKey: a required key is absent from a window record.
	ErrMissingKey = errors.New("required key missing")
	// ErrWrongType: a required key has a variant type other than the table's.
	ErrWrongType = errors.New("wrong variant type")
)

// WindowType is window_type (MetaWindowType name without META_WINDOW_).
// Strings outside the table map to WindowTypeUnknown, which is not NORMAL.
type WindowType int

// Window types of docs/protocol.md §2.3 (mutter window.h L47-L67).
const (
	WindowTypeUnknown WindowType = iota
	WindowTypeNormal
	WindowTypeDesktop
	WindowTypeDock
	WindowTypeDialog
	WindowTypeModalDialog
	WindowTypeToolbar
	WindowTypeMenu
	WindowTypeUtility
	WindowTypeSplashscreen
	WindowTypeDropdownMenu
	WindowTypePopupMenu
	WindowTypeTooltip
	WindowTypeNotification
	WindowTypeCombo
	WindowTypeDND
	WindowTypeOverrideOther
)

// ClientType is client_type. Strings other than "WAYLAND" and "X11" map to
// ClientTypeUnknown.
type ClientType int

// Client types of docs/protocol.md §2.3 (mutter window.h L74-L78).
const (
	ClientTypeUnknown ClientType = iota
	ClientTypeWayland
	ClientTypeX11
)

// MaximizeFlags is maximize_flags. Only the known bits are kept.
type MaximizeFlags uint32

// Known maximize_flags bits (meta-enums.h L357-L360).
const (
	MaximizeHorizontal MaximizeFlags = 1
	MaximizeVertical   MaximizeFlags = 2
)

// Rect is frame_rect, carried without conversion (FR-113): logical pixels.
type Rect struct {
	X, Y, W, H int32
}

// SizeKnown reports whether the size is known: w ≤ 0 or h ≤ 0 means it is not
// (w = 0 or h = 0 on Wayland before the first buffer; docs/protocol.md §2.3).
func (r Rect) SizeKnown() bool { return r.W > 0 && r.H > 0 }

// Monitor is monitor: connector, vendor, product, serial.
type Monitor struct {
	Connector, Vendor, Product, Serial string
}

// Window is one validated GetWindows record. It holds the keys of
// docs/protocol.md §2.3 and nothing else (no title, no startup_id).
//
// Keys that can carry a "absent" value (§2.3) are read through comma-ok
// accessors; ok is false for the "absent" value, and the returned value is then
// meaningless.
type Window struct {
	ID              string
	StableSequence  uint32
	WindowType      WindowType
	ClientType      ClientType
	FrameRect       Rect
	OnAllWorkspaces bool
	MaximizeFlags   MaximizeFlags
	Fullscreen      bool
	Minimized       bool
	Above           bool
	StackingIndex   uint32
	HasFocus        bool

	pid              uint32
	appID            string
	gtkApplicationID string
	sandboxedAppID   string
	wmClass          string
	transientFor     string
	workspace        int32
	monitor          Monitor
	gtkWindowPath    string
}

// PID returns pid; ok is false for the "absent" value 0.
func (w Window) PID() (pid uint32, ok bool) { return w.pid, w.pid != 0 }

// AppID returns app_id; ok is false for the "absent" value "".
func (w Window) AppID() (id string, ok bool) { return w.appID, w.appID != "" }

// GtkApplicationID returns gtk_application_id; ok is false for "".
func (w Window) GtkApplicationID() (id string, ok bool) {
	return w.gtkApplicationID, w.gtkApplicationID != ""
}

// GtkWindowObjectPath returns gtk_window_object_path (extension 1.2); ok is
// false for "" and for an older extension, which does not send it.
func (w Window) GtkWindowObjectPath() (path string, ok bool) {
	return w.gtkWindowPath, w.gtkWindowPath != ""
}

// SandboxedAppID returns sandboxed_app_id; ok is false for "".
func (w Window) SandboxedAppID() (id string, ok bool) {
	return w.sandboxedAppID, w.sandboxedAppID != ""
}

// WMClass returns wm_class; ok is false for "".
func (w Window) WMClass() (class string, ok bool) { return w.wmClass, w.wmClass != "" }

// GUIApplicationID is the application id of the preppy GUI (specs/gui
// FR-801); its .desktop id is GUIApplicationID + ".desktop".
const GUIApplicationID = "io.github.bakiatmaca.Preppy.Gui"

// PreppyGUI reports whether w is a window of the preppy GUI: its
// gtk_application_id is GUIApplicationID or its app_id is the GUI's .desktop
// id. Such a window is never recorded (specs/record FR-204) and never makes
// an application already open (specs/restore FR-310; specs/gui FR-813).
func (w Window) PreppyGUI() bool {
	return w.gtkApplicationID == GUIApplicationID || w.appID == GUIApplicationID+".desktop"
}

// TransientFor returns the parent window's id; ok is false for "".
func (w Window) TransientFor() (id string, ok bool) { return w.transientFor, w.transientFor != "" }

// Workspace returns the workspace index; ok is false for the "absent" value -1.
func (w Window) Workspace() (index int32, ok bool) { return w.workspace, w.workspace != -1 }

// Monitor returns the window's monitor. Only an empty connector means
// "no monitor" (ok false); empty vendor, product or serial do not.
func (w Window) Monitor() (m Monitor, ok bool) { return w.monitor, w.monitor.Connector != "" }

// MinWindowObjectPathMinor is the oldest extension minor version whose
// window record carries gtk_window_object_path (docs/protocol.md §2.3, v1.2).
const MinWindowObjectPathMinor uint32 = 2

// requiredByMinor holds the required keys per extension minor version, one
// entry per minor (docs/protocol.md §2.3 lists only the minors that add keys).
// Each row holds all keys of the earlier rows: removing a key is an
// incompatible change (§4).
var requiredByMinor = [][]string{
	0: v0Keys(),
	// v1.1 added PlaceWindow, no key: the same keys as 0.
	1: v0Keys(),
	2: append(v0Keys(), "gtk_window_object_path"),
}

// v0Keys is a copy of the minor 0 row.
func v0Keys() []string {
	return []string{
		"id", "stable_sequence", "pid", "app_id", "gtk_application_id",
		"sandboxed_app_id", "wm_class", "window_type", "transient_for",
		"client_type", "frame_rect", "monitor", "workspace", "on_all_workspaces",
		"maximize_flags", "fullscreen", "minimized", "above", "stacking_index",
		"has_focus",
	}
}

// RequiredKeys returns the required keys for an extension of minor version
// minor. A minor above the highest known one uses the highest known row.
func RequiredKeys(minor uint32) []string {
	i := len(requiredByMinor) - 1
	if uint64(minor) < uint64(i) {
		i = int(minor)
	}
	return slices.Clone(requiredByMinor[i])
}

// windowTypes maps window_type strings to WindowType (mutter window.h L47-L67).
var windowTypes = map[string]WindowType{
	"NORMAL":         WindowTypeNormal,
	"DESKTOP":        WindowTypeDesktop,
	"DOCK":           WindowTypeDock,
	"DIALOG":         WindowTypeDialog,
	"MODAL_DIALOG":   WindowTypeModalDialog,
	"TOOLBAR":        WindowTypeToolbar,
	"MENU":           WindowTypeMenu,
	"UTILITY":        WindowTypeUtility,
	"SPLASHSCREEN":   WindowTypeSplashscreen,
	"DROPDOWN_MENU":  WindowTypeDropdownMenu,
	"POPUP_MENU":     WindowTypePopupMenu,
	"TOOLTIP":        WindowTypeTooltip,
	"NOTIFICATION":   WindowTypeNotification,
	"COMBO":          WindowTypeCombo,
	"DND":            WindowTypeDND,
	"OVERRIDE_OTHER": WindowTypeOverrideOther,
}

// clientTypes maps client_type strings to ClientType (mutter window.h L74-L78).
var clientTypes = map[string]ClientType{
	"WAYLAND": ClientTypeWayland,
	"X11":     ClientTypeX11,
}

// field is how one key of docs/protocol.md §2.3 is read: its variant
// signature and how its value is stored. set is called only after the
// signature matched.
type field struct {
	sig string
	set func(w *Window, v dbus.Variant) error
}

func str(dst func(*Window) *string) field {
	return field{"s", func(w *Window, v dbus.Variant) error {
		*dst(w) = v.Value().(string)
		return nil
	}}
}

func u32(dst func(*Window) *uint32) field {
	return field{"u", func(w *Window, v dbus.Variant) error {
		*dst(w) = v.Value().(uint32)
		return nil
	}}
}

func boolean(dst func(*Window) *bool) field {
	return field{"b", func(w *Window, v dbus.Variant) error {
		*dst(w) = v.Value().(bool)
		return nil
	}}
}

// fields covers every key of every row of requiredByMinor.
var fields = map[string]field{
	"id":                     str(func(w *Window) *string { return &w.ID }),
	"stable_sequence":        u32(func(w *Window) *uint32 { return &w.StableSequence }),
	"pid":                    u32(func(w *Window) *uint32 { return &w.pid }),
	"app_id":                 str(func(w *Window) *string { return &w.appID }),
	"gtk_application_id":     str(func(w *Window) *string { return &w.gtkApplicationID }),
	"sandboxed_app_id":       str(func(w *Window) *string { return &w.sandboxedAppID }),
	"gtk_window_object_path": str(func(w *Window) *string { return &w.gtkWindowPath }),
	"wm_class":               str(func(w *Window) *string { return &w.wmClass }),
	"window_type": {"s", func(w *Window, v dbus.Variant) error {
		w.WindowType = windowTypes[v.Value().(string)] // absent → WindowTypeUnknown
		return nil
	}},
	"transient_for": str(func(w *Window) *string { return &w.transientFor }),
	"client_type": {"s", func(w *Window, v dbus.Variant) error {
		w.ClientType = clientTypes[v.Value().(string)] // absent → ClientTypeUnknown
		return nil
	}},
	"frame_rect": {"(iiii)", func(w *Window, v dbus.Variant) error {
		return v.Store(&w.FrameRect)
	}},
	"monitor": {"(ssss)", func(w *Window, v dbus.Variant) error {
		return v.Store(&w.monitor)
	}},
	"workspace": {"i", func(w *Window, v dbus.Variant) error {
		w.workspace = v.Value().(int32)
		return nil
	}},
	"on_all_workspaces": boolean(func(w *Window) *bool { return &w.OnAllWorkspaces }),
	"maximize_flags": {"u", func(w *Window, v dbus.Variant) error {
		w.MaximizeFlags = MaximizeFlags(v.Value().(uint32)) & (MaximizeHorizontal | MaximizeVertical)
		return nil
	}},
	"fullscreen":     boolean(func(w *Window) *bool { return &w.Fullscreen }),
	"minimized":      boolean(func(w *Window) *bool { return &w.Minimized }),
	"above":          boolean(func(w *Window) *bool { return &w.Above }),
	"stacking_index": u32(func(w *Window) *uint32 { return &w.StackingIndex }),
	"has_focus":      boolean(func(w *Window) *bool { return &w.HasFocus }),
}

// ParseWindows validates the GetWindows records of an extension of minor
// version minor and converts them. On any error it returns no windows.
// Unknown keys are ignored.
func ParseWindows(minor uint32, recs []map[string]dbus.Variant) ([]Window, error) {
	keys := RequiredKeys(minor)
	ws := make([]Window, 0, len(recs))
	for i, rec := range recs {
		w, err := parseWindow(keys, rec)
		if err != nil {
			return nil, fmt.Errorf("extproto: window record %d%s: %w", i, recordID(rec), err)
		}
		ws = append(ws, w)
	}
	return ws, nil
}

// recordID names the record's id for error messages, if it has a usable one.
func recordID(rec map[string]dbus.Variant) string {
	v, ok := rec["id"]
	if !ok || v.Signature().String() != "s" {
		return ""
	}
	id, _ := v.Value().(string)
	if id == "" {
		return ""
	}
	return fmt.Sprintf(" (id %q)", id)
}

func parseWindow(keys []string, rec map[string]dbus.Variant) (Window, error) {
	var w Window
	for _, key := range keys {
		f := fields[key]
		v, ok := rec[key]
		if !ok {
			return Window{}, fmt.Errorf("key %q: %w", key, ErrMissingKey)
		}
		if got := v.Signature().String(); got != f.sig {
			return Window{}, fmt.Errorf("key %q: %w: got %q, want %q", key, ErrWrongType, got, f.sig)
		}
		if err := f.set(&w, v); err != nil {
			return Window{}, fmt.Errorf("key %q: %w: %v", key, ErrWrongType, err)
		}
	}
	return w, nil
}
