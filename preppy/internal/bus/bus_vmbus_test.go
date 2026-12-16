// SPDX-License-Identifier: GPL-2.0-or-later

//go:build vmbus

// Real-bus tests. Run on the test VM with tools/vm-bus-test.sh, which starts
// a private session bus (dbus-run-session) with no gnome-shell on it.
package bus

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// requireIsolatedBus stops the test unless tools/vm-bus-test.sh started it,
// so that a stray run never talks to the main session bus.
func requireIsolatedBus(t *testing.T) {
	t.Helper()
	if os.Getenv("PREPPY_BUSTEST") == "" {
		t.Fatal("PREPPY_BUSTEST is not set: run through tools/vm-bus-test.sh")
	}
}

// dbusErrorName returns the D-Bus error name carried by err, or "".
func dbusErrorName(err error) string {
	var pe *dbus.Error
	if errors.As(err, &pe) {
		return pe.Name
	}
	var ve dbus.Error
	if errors.As(err, &ve) {
		return ve.Name
	}
	return ""
}

// TestShellNotRunning measures FR-109 (e): the error name the bus returns
// when org.gnome.Shell has no owner (docs/protocol.md §5.2, §7).
func TestShellNotRunning(t *testing.T) {
	requireIsolatedBus(t)

	conn, err := ConnectSession()
	if err != nil {
		t.Fatalf("ConnectSession: %v", err)
	}
	defer conn.Close()

	calls := []struct {
		name, path, method string
		args               []any
	}{
		{"Preppy1.GetWindows", "/org/gnome/Shell/Extensions/Preppy",
			"org.gnome.Shell.Extensions.Preppy1.GetWindows", nil},
		{"Extensions.GetExtensionInfo", "/org/gnome/Shell",
			"org.gnome.Shell.Extensions.GetExtensionInfo", []any{"preppy@bakiatmaca.github.io"}},
	}
	for _, c := range calls {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			obj := conn.Object("org.gnome.Shell", dbus.ObjectPath(c.path))
			err := obj.CallWithContext(ctx, c.method, 0, c.args...).Err
			if err == nil {
				t.Fatal("call succeeded; expected org.gnome.Shell to have no owner")
			}
			name := dbusErrorName(err)
			t.Logf("observed error name: %q (message: %v)", name, err)
			switch name {
			case "org.freedesktop.DBus.Error.ServiceUnknown",
				"org.freedesktop.DBus.Error.NameHasNoOwner":
			default:
				t.Fatalf("error name %q (%v); want ServiceUnknown or NameHasNoOwner", name, err)
			}
		})
	}
}
