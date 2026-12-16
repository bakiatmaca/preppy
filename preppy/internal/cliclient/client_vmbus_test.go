// SPDX-License-Identifier: GPL-2.0-or-later

//go:build vmbus

// Real-bus tests. Run on the test VM with tools/vm-bus-test.sh, which starts
// a private session bus (dbus-run-session).
package cliclient

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/service"
)

const preppy2 = "io.github.bakiatmaca.Preppy2"

// requireIsolatedBus stops the test unless tools/vm-bus-test.sh started it,
// so that a stray run never takes the name on the main session bus.
func requireIsolatedBus(t *testing.T) {
	t.Helper()
	if os.Getenv("PREPPY_BUSTEST") == "" {
		t.Fatal("PREPPY_BUSTEST is not set: run through tools/vm-bus-test.sh")
	}
}

func connect(t *testing.T) *dbus.Conn {
	t.Helper()
	conn, err := bus.ConnectSession()
	if err != nil {
		t.Fatalf("ConnectSession: %v", err)
	}
	return conn
}

func takeName(t *testing.T, conn *dbus.Conn) {
	t.Helper()
	reply, err := conn.RequestName(service.BusName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("RequestName: reply %d, err %v", reply, err)
	}
}

// closeDaemon closes a fake daemon's connection and waits until the bus
// has dropped its name.
func closeDaemon(t *testing.T, daemon, client *dbus.Conn) {
	t.Helper()
	daemon.Close()
	for i := 0; i < 100; i++ {
		var has bool
		if err := client.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, service.BusName).Store(&has); err != nil {
			t.Fatalf("NameHasOwner: %v", err)
		}
		if !has {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s still owned after the fake daemon closed", service.BusName)
}

func handshake(t *testing.T, client *dbus.Conn) (uint32, extproto.Result) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	v, r := Handshake(ctx, client)
	t.Logf("Handshake: version %d, result %q, exit %d, message %q", v, r.Name(), r.ExitCode(), r.Message())
	return v, r
}

func expectIncompatible(t *testing.T, r extproto.Result) {
	t.Helper()
	if r.ExitCode() == 0 || r.ExitCode() != 7 {
		t.Errorf("exit code %d, want 7 (non-zero)", r.ExitCode())
	}
	if !strings.Contains(r.Message(), "versions are incompatible") {
		t.Errorf("message %q does not state the version mismatch", r.Message())
	}
}

// FR-110 / AC-110b and the "preppyd not running" case, on a real bus.
func TestHandshake(t *testing.T) {
	requireIsolatedBus(t)
	client := connect(t)
	defer client.Close()

	t.Run("no daemon", func(t *testing.T) {
		_, r := handshake(t, client)
		if r.ExitCode() != 9 || !strings.Contains(r.Message(), "preppyd is not running") {
			t.Errorf("got exit %d %q, want 9 and \"preppyd is not running\"", r.ExitCode(), r.Message())
		}
	})

	// AC-110b: a daemon publishing only Preppy2 (with its own Version).
	t.Run("only Preppy2 with properties", func(t *testing.T) {
		daemon := connect(t)
		if _, err := prop.Export(daemon, service.Path, prop.Map{
			preppy2: {"Version": {Value: uint32(0), Emit: prop.EmitFalse}},
		}); err != nil {
			t.Fatalf("export Preppy2: %v", err)
		}
		takeName(t, daemon)
		defer closeDaemon(t, daemon, client)
		_, r := handshake(t, client)
		expectIncompatible(t, r)
	})

	// The same with no Properties interface on the object at all.
	t.Run("only Preppy2 methods", func(t *testing.T) {
		daemon := connect(t)
		if err := daemon.ExportMethodTable(map[string]any{
			"Ping": func() *dbus.Error { return nil },
		}, service.Path, preppy2); err != nil {
			t.Fatalf("export Preppy2: %v", err)
		}
		takeName(t, daemon)
		defer closeDaemon(t, daemon, client)
		_, r := handshake(t, client)
		expectIncompatible(t, r)
	})

	// Nothing at the daemon's path.
	t.Run("name owned, no object", func(t *testing.T) {
		daemon := connect(t)
		takeName(t, daemon)
		defer closeDaemon(t, daemon, client)
		_, r := handshake(t, client)
		expectIncompatible(t, r)
	})

	// Version of a type other than u: general failure (exit 1).
	t.Run("Version not u", func(t *testing.T) {
		daemon := connect(t)
		if _, err := prop.Export(daemon, service.Path, prop.Map{
			service.Interface: {"Version": {Value: "0", Emit: prop.EmitFalse}},
		}); err != nil {
			t.Fatalf("export: %v", err)
		}
		takeName(t, daemon)
		defer closeDaemon(t, daemon, client)
		_, r := handshake(t, client)
		if r.ExitCode() != 1 || !strings.Contains(r.Message(), "Version") {
			t.Errorf("got exit %d %q, want 1 naming Version", r.ExitCode(), r.Message())
		}
	})

	// The real service: success, its minor version.
	t.Run("real service", func(t *testing.T) {
		daemon := connect(t)
		if err := service.Start(daemon, nil, nil); err != nil {
			t.Fatalf("service.Start: %v", err)
		}
		defer closeDaemon(t, daemon, client)
		v, r := handshake(t, client)
		if r.ExitCode() != 0 || r.Name() != "" || v != service.Minor {
			t.Errorf("got version %d, %q exit %d; want %d, success", v, r.Name(), r.ExitCode(), service.Minor)
		}
	})

	// The distinct exit codes of FR-110 differ from each other and from the
	// extension results.
	t.Run("codes", func(t *testing.T) {
		codes := []int{
			extproto.DaemonIncompatible("").ExitCode(),
			extproto.DaemonNotRunning("").ExitCode(),
			extproto.DaemonFailed("").ExitCode(),
		}
		if codes[0] != 7 || codes[1] != 9 || codes[2] != 1 {
			t.Errorf("codes = %v, want [7 9 1]", codes)
		}
	})
}
