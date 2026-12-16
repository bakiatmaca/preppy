// SPDX-License-Identifier: GPL-2.0-or-later

// Package bus wraps the godbus/dbus/v5 connection used by preppyd.
package bus

import (
	"context"
	"fmt"

	"github.com/godbus/dbus/v5"
)

// ConnectSession opens a private connection to the session bus and
// authenticates it. The caller owns the returned connection and must Close it.
func ConnectSession() (*dbus.Conn, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("connect session bus: %w", err)
	}
	return conn, nil
}

// Caller makes one method call and returns the reply body; a D-Bus error
// reply is returned as a dbus.Error. Packages that call a service other than
// org.gnome.Shell take a Caller so tests can pass a fake.
type Caller interface {
	Call(ctx context.Context, dest string, path dbus.ObjectPath, method string, flags dbus.Flags, args ...any) ([]any, error)
}

// ConnCaller is the Caller over a godbus connection.
type ConnCaller struct{ Conn *dbus.Conn }

// Call implements Caller.
func (c ConnCaller) Call(ctx context.Context, dest string, path dbus.ObjectPath, method string, flags dbus.Flags, args ...any) ([]any, error) {
	call := c.Conn.Object(dest, path).CallWithContext(ctx, method, flags, args...)
	if call.Err != nil {
		return nil, call.Err
	}
	return call.Body, nil
}
