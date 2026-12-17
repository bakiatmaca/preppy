// SPDX-License-Identifier: GPL-2.0-or-later
//go:build vmbus

package cliclient

import (
	"context"
	"testing"
	"time"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/daemon"
	"github.com/bakiatmaca/preppy/preppy/internal/service"
	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
)

// The CLI side of the record methods against the real service and recorder
// on a bus without gnome-shell (T-210): the daemon's results arrive with
// their own exit codes (AC-215).
func TestRecordOverBus(t *testing.T) {
	requireIsolatedBus(t)
	client := connect(t)
	daemonConn := connect(t)
	rec := daemon.NewRecorder(daemon.New(shellclient.New(daemonConn), "/test/preppyd"), daemon.RecorderDeps{})
	if err := service.Start(daemonConn, rec, nil); err != nil {
		t.Fatalf("service.Start: %v", err)
	}
	defer closeDaemon(t, daemonConn, client)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	minor, r := Handshake(ctx, client)
	if r.Name() != "" || RequireRecord(minor).Name() != "" {
		t.Fatalf("handshake: minor %d, %q", minor, r.Name())
	}
	c := bus.ConnCaller{Conn: client}
	if r := RecordStart(ctx, c); r.Name() != "ShellNotRunning" || r.ExitCode() != 6 {
		t.Errorf("RecordStart = %q/%d %q, want ShellNotRunning/6", r.Name(), r.ExitCode(), r.Message())
	} else {
		t.Logf("RecordStart: exit %d %q", r.ExitCode(), r.Message())
	}
	if _, r := RecordStop(ctx, c, "default"); r.Name() != "NoRecording" || r.ExitCode() != 14 {
		t.Errorf("RecordStop = %q/%d, want NoRecording/14", r.Name(), r.ExitCode())
	} else {
		t.Logf("RecordStop: exit %d %q", r.ExitCode(), r.Message())
	}
}
