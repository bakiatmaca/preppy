// SPDX-License-Identifier: GPL-2.0-or-later

// Package cliclient is the CLI's client of preppyd: the version handshake of
// docs/protocol.md §4 (CLI side, FR-110) and the record methods (§3.1).
package cliclient

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/service"
)

// interfaceMissing are the errors of Properties.Get(Preppy1, Version) that
// mean the daemon does not publish io.github.bakiatmaca.Preppy1: the standard
// names, GDBus's InvalidArgs ("No such interface") and godbus prop's names.
var interfaceMissing = map[string]bool{
	"org.freedesktop.DBus.Error.UnknownMethod":                true,
	"org.freedesktop.DBus.Error.UnknownObject":                true,
	"org.freedesktop.DBus.Error.UnknownInterface":             true,
	"org.freedesktop.DBus.Error.UnknownProperty":              true,
	"org.freedesktop.DBus.Error.InvalidArgs":                  true,
	"org.freedesktop.DBus.Properties.Error.InterfaceNotFound": true,
	"org.freedesktop.DBus.Properties.Error.PropertyNotFound":  true,
}

// noOwner are the errors that mean io.github.bakiatmaca.Preppy has no owner
// (ServiceUnknown observed in T-002; NameHasNoOwner handled the same way).
var noOwner = map[string]bool{
	"org.freedesktop.DBus.Error.ServiceUnknown": true,
	"org.freedesktop.DBus.Error.NameHasNoOwner": true,
}

// Handshake reads io.github.bakiatmaca.Preppy1.Version from preppyd on conn.
// On success it returns the daemon's minor version and the zero Result;
// otherwise a DaemonIncompatible, DaemonNotRunning or DaemonFailed result.
func Handshake(ctx context.Context, conn *dbus.Conn) (uint32, extproto.Result) {
	call := conn.Object(service.BusName, service.Path).CallWithContext(ctx,
		"org.freedesktop.DBus.Properties.Get", 0, service.Interface, "Version")
	if call.Err != nil {
		return 0, classify(call.Err)
	}
	if len(call.Body) == 1 {
		if v, ok := call.Body[0].(dbus.Variant); ok {
			if n, ok := v.Value().(uint32); ok {
				return n, extproto.Result{}
			}
			return 0, extproto.DaemonFailed("Version type " + v.Signature().String() + ", expected u")
		}
	}
	return 0, extproto.DaemonFailed("Properties.Get Version: unexpected reply")
}

// classify turns a failed Properties.Get into a CLI result.
func classify(err error) extproto.Result {
	var de dbus.Error
	var dp *dbus.Error
	switch {
	case errors.As(err, &de):
	case errors.As(err, &dp) && dp != nil:
		de = *dp
	default:
		return extproto.DaemonFailed(err.Error())
	}
	switch {
	case interfaceMissing[de.Name]:
		return extproto.DaemonIncompatible(service.Interface + " interface missing: " + de.Name)
	case noOwner[de.Name]:
		return extproto.DaemonNotRunning(de.Name)
	}
	return extproto.DaemonFailed(de.Error() + " (" + de.Name + ")")
}

// MinRecordMinor is the oldest io.github.bakiatmaca.Preppy1 minor version
// with RecordStart (docs/protocol.md §4: v1.1). Stop needs MinProfileMinor.
const MinRecordMinor uint32 = 1

// RequireRecord checks the handshake's minor version for the record
// methods: an older daemon is DaemonIncompatible (exit 7, protocol.md §4).
func RequireRecord(minor uint32) extproto.Result {
	if minor < MinRecordMinor {
		return extproto.DaemonIncompatible(fmt.Sprintf("preppyd interface version 1.%d, recording needs 1.%d", minor, MinRecordMinor))
	}
	return extproto.Result{}
}

// MinProfileMinor is the oldest io.github.bakiatmaca.Preppy1 minor version
// with RecordStopProfile and RestorePlanProfile (docs/protocol.md §4: v1.4).
const MinProfileMinor uint32 = 4

// RequireProfiles checks the handshake's minor version for the profile
// methods: an older daemon is DaemonIncompatible (exit 7, specs/profiles
// FR-608).
func RequireProfiles(minor uint32) extproto.Result {
	if minor < MinProfileMinor {
		return extproto.DaemonIncompatible(fmt.Sprintf("preppyd interface version 1.%d, profiles need 1.%d", minor, MinProfileMinor))
	}
	return extproto.Result{}
}

// StopResult is RecordStopProfile's reply.
type StopResult struct {
	Path     string
	Windows  uint32
	Warnings []string
}

// MinCancelMinor is the oldest io.github.bakiatmaca.Preppy1 minor version
// with RecordCancel (docs/protocol.md §4: v1.6; specs/record FR-220).
const MinCancelMinor uint32 = 6

// RequireCancel is DaemonIncompatible when the daemon's minor version has no
// RecordCancel.
func RequireCancel(minor uint32) extproto.Result {
	if minor < MinCancelMinor {
		return extproto.DaemonIncompatible(fmt.Sprintf("preppyd interface version 1.%d, cancel needs 1.%d", minor, MinCancelMinor))
	}
	return extproto.Result{}
}

// RecordCancel calls Cancel (specs/record FR-220).
func RecordCancel(ctx context.Context, c bus.Caller) extproto.Result {
	_, err := c.Call(ctx, service.BusName, service.Path, service.Interface+".RecordCancel", 0)
	if err != nil {
		return callResult(err)
	}
	return extproto.Result{}
}

// RecordStart calls Start (specs/record FR-201).
func RecordStart(ctx context.Context, c bus.Caller) extproto.Result {
	_, err := c.Call(ctx, service.BusName, service.Path, service.Interface+".RecordStart", 0)
	if err != nil {
		return callResult(err)
	}
	return extproto.Result{}
}

// RecordStop calls Stop into profile (FR-203…FR-206, FR-213b, FR-214a;
// specs/profiles FR-603).
func RecordStop(ctx context.Context, c bus.Caller, profile string) (StopResult, extproto.Result) {
	body, err := c.Call(ctx, service.BusName, service.Path, service.Interface+".RecordStopProfile", 0, profile)
	if err != nil {
		return StopResult{}, callResult(err)
	}
	if len(body) == 3 {
		path, ok1 := body[0].(string)
		n, ok2 := body[1].(uint32)
		warns, ok3 := body[2].([]string)
		if ok1 && ok2 && ok3 {
			return StopResult{Path: path, Windows: n, Warnings: warns}, extproto.Result{}
		}
	}
	return StopResult{}, extproto.DaemonFailed(fmt.Sprintf("RecordStopProfile: unexpected reply %v", body))
}

// callResult turns a failed record call into a result: a daemon result
// (io.github.bakiatmaca.Preppy1.Error.<Result>, body = detail) keeps its own
// exit code and message; bus errors become the Daemon* results.
func callResult(err error) extproto.Result {
	var de dbus.Error
	var dp *dbus.Error
	switch {
	case errors.As(err, &de):
	case errors.As(err, &dp) && dp != nil:
		de = *dp
	default:
		return extproto.DaemonFailed(err.Error())
	}
	if name, ok := strings.CutPrefix(de.Name, service.ErrorPrefix); ok {
		detail := ""
		if len(de.Body) > 0 {
			detail, _ = de.Body[0].(string)
		}
		if r, ok := extproto.ResultFromName(name, detail); ok {
			return r
		}
		return extproto.DaemonFailed("unknown result " + name + ": " + detail)
	}
	return classify(de)
}
