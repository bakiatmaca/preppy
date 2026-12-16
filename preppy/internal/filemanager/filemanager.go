// SPDX-License-Identifier: GPL-2.0-or-later

// Package filemanager reads the folders open in Nautilus from
// org.freedesktop.FileManager1.OpenWindowsWithLocations (specs/record
// FR-218). Nautilus-specific by design (design.md §D); nautilus-51.1 ships
// the property (binary checked, not yet observed live: specs/record T-211).
package filemanager

import (
	"context"
	"fmt"
	"strings"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
)

// FileManager1's bus name, object path and property.
const (
	BusName                  = "org.freedesktop.FileManager1"
	Path     dbus.ObjectPath = "/org/freedesktop/FileManager1"
	Property                 = "OpenWindowsWithLocations"
)

// AppID and GtkApplicationID identify a Nautilus window.
const (
	AppID            = "org.gnome.Nautilus.desktop"
	GtkApplicationID = "org.gnome.Nautilus"
)

const warnPrefix = "Could not read Files locations"

// IsNautilus reports whether a window with these ids is a Nautilus window.
func IsNautilus(appID, gtkApplicationID string) bool {
	return appID == AppID || gtkApplicationID == GtkApplicationID
}

// Locations returns OpenWindowsWithLocations: Nautilus window object path →
// location URIs. The call does not start Nautilus (FlagNoAutoStart). On any
// failure it returns nil ("absent") and a warning naming the cause (FR-218).
func Locations(ctx context.Context, c bus.Caller) (map[string][]string, string) {
	body, err := c.Call(ctx, BusName, Path, "org.freedesktop.DBus.Properties.Get", dbus.FlagNoAutoStart, BusName, Property)
	if err != nil {
		return nil, warn(err)
	}
	if len(body) != 1 {
		return nil, warn(fmt.Errorf("Properties.Get: %d values in reply", len(body)))
	}
	v, ok := body[0].(dbus.Variant)
	if !ok {
		return nil, warn(fmt.Errorf("Properties.Get: reply is %T, want v", body[0]))
	}
	locs, ok := v.Value().(map[string][]string)
	if !ok {
		return nil, warn(fmt.Errorf("%s is %s, want a{sas}", Property, v.Signature()))
	}
	return locs, ""
}

func warn(err error) string {
	if e, ok := err.(dbus.Error); ok {
		return fmt.Sprintf("%s: %s: %s", warnPrefix, e.Name, strings.TrimSpace(fmt.Sprint(e.Body...)))
	}
	return fmt.Sprintf("%s: %v", warnPrefix, err)
}
