// SPDX-License-Identifier: GPL-2.0-or-later

// Package display reads the monitor topology from
// org.gnome.Mutter.DisplayConfig (specs/record FR-208, FR-219). It needs no
// extension (design.md: from Mutter DisplayConfig, in the daemon, without the extension).
package display

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/record"
)

// DisplayConfig's bus name, object path and method.
const (
	BusName                 = "org.gnome.Mutter.DisplayConfig"
	Path    dbus.ObjectPath = "/org/gnome/Mutter/DisplayConfig"
	method                  = BusName + ".GetCurrentState"
)

// warnPrefix starts every warning; the CLI shows it as is.
const warnPrefix = "Could not read monitor information"

// The parts of the GetCurrentState reply that are read:
// (u serial, a((ssss)a(siiddada{sv})a{sv}) monitors, a(iiduba(ssss)a{sv}), a{sv}).
type monitorSpec struct{ Connector, Vendor, Product, Serial string }
type monitorMode struct {
	ID                 string
	Width, Height      int32
	Refresh, Preferred float64
	Scales             []float64
	Props              map[string]dbus.Variant
}
type monitor struct {
	Spec  monitorSpec
	Modes []monitorMode
	Props map[string]dbus.Variant
}
type logicalMonitor struct {
	X, Y      int32
	Scale     float64
	Transform uint32
	Primary   bool
	Monitors  []monitorSpec
	Props     map[string]dbus.Variant
}

// layoutPhysical is the "layout-mode" value in which logical monitor sizes
// are not divided by the scale (DisplayConfig XML; not verified on a session,
// docs/protocol.md §2.4). Any other value, or none, is the logical layout.
const layoutPhysical = 2

// Monitors returns the connected monitors sorted by connector, and "" (FR-208,
// FR-219). On any failure it returns nil ("absent") and a warning naming the
// cause; the recording goes on.
func Monitors(ctx context.Context, c bus.Caller) ([]record.Monitor, string) {
	body, err := c.Call(ctx, BusName, Path, method, 0)
	if err != nil {
		return nil, warn(err)
	}
	if len(body) < 4 {
		return nil, warn(fmt.Errorf("GetCurrentState: %d values in reply", len(body)))
	}
	var (
		mons    []monitor
		logical []logicalMonitor
		props   map[string]dbus.Variant
	)
	if err := dbus.Store(body[1:4], &mons, &logical, &props); err != nil {
		return nil, warn(fmt.Errorf("GetCurrentState: %w", err))
	}
	physical := false
	if v, ok := props["layout-mode"]; ok {
		if u, ok := v.Value().(uint32); ok && u == layoutPhysical {
			physical = true
		}
	}
	out := make([]record.Monitor, 0, len(mons))
	for _, m := range mons {
		out = append(out, record.Monitor{
			MonitorID: record.MonitorID{
				Connector: m.Spec.Connector,
				Vendor:    m.Spec.Vendor,
				Product:   m.Spec.Product,
				Serial:    m.Spec.Serial,
			},
			Logical: place(m, logical, physical),
		})
	}
	slices.SortFunc(out, func(a, b record.Monitor) int { return strings.Compare(a.Connector, b.Connector) })
	return out, ""
}

// place finds m's logical monitor (by connector) and its size from m's
// current mode. nil if m is in no logical monitor (disabled) or has no
// current mode. In the logical layout the size is the mode size divided by
// the scale and rounded, as mutter does; a 90° or 270° transform swaps width
// and height.
func place(m monitor, logical []logicalMonitor, physical bool) *record.Logical {
	var cur *monitorMode
	for i := range m.Modes {
		if v, ok := m.Modes[i].Props["is-current"]; ok {
			if b, ok := v.Value().(bool); ok && b {
				cur = &m.Modes[i]
				break
			}
		}
	}
	if cur == nil {
		return nil
	}
	for _, lm := range logical {
		if !slices.ContainsFunc(lm.Monitors, func(s monitorSpec) bool { return s.Connector == m.Spec.Connector }) {
			continue
		}
		w, h := float64(cur.Width), float64(cur.Height)
		if lm.Transform%2 == 1 {
			w, h = h, w
		}
		if !physical && lm.Scale > 0 {
			w, h = math.Round(w/lm.Scale), math.Round(h/lm.Scale)
		}
		return &record.Logical{
			X: lm.X, Y: lm.Y, Width: int32(w), Height: int32(h),
			Scale: lm.Scale, Transform: lm.Transform, Primary: lm.Primary,
		}
	}
	return nil
}

func warn(err error) string {
	if e, ok := err.(dbus.Error); ok {
		return fmt.Sprintf("%s: %s: %s", warnPrefix, e.Name, strings.TrimSpace(fmt.Sprint(e.Body...)))
	}
	return fmt.Sprintf("%s: %v", warnPrefix, err)
}
