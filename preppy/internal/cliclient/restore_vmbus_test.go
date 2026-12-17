// SPDX-License-Identifier: GPL-2.0-or-later
//go:build vmbus

package cliclient

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/daemon"
	"github.com/bakiatmaca/preppy/preppy/internal/service"
	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
)

// The CLI side of the restore methods against the real service and
// restorer on a bus without gnome-shell (specs/restore T-310). The recording
// file is looked for in a temporary XDG_STATE_HOME (and XDG_CONFIG_HOME, the
// old place), never the user's.
func TestRestoreOverBus(t *testing.T) {
	requireIsolatedBus(t)
	client := connect(t)
	daemonConn := connect(t)
	cfg := t.TempDir()
	shell := shellclient.New(daemonConn)
	res := daemon.NewRestorer(daemon.New(shell, "/test/preppyd"), shell, daemon.RestorerDeps{
		Getenv: func(k string) string {
			if k == "XDG_STATE_HOME" || k == "XDG_CONFIG_HOME" {
				return cfg
			}
			return ""
		},
	})
	rec := daemon.NewRecorder(daemon.New(shell, "/test/preppyd"), daemon.RecorderDeps{})
	if err := service.Start(daemonConn, rec, res); err != nil {
		t.Fatalf("service.Start: %v", err)
	}
	defer closeDaemon(t, daemonConn, client)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	minor, r := Handshake(ctx, client)
	if r.Name() != "" || RequireProfiles(minor).Name() != "" {
		t.Fatalf("handshake: minor %d, %q", minor, r.Name())
	}
	c := bus.ConnCaller{Conn: client}
	_, _, _, r = RestorePlan(ctx, c, "default")
	if r.Name() != "RecordingMissing" || r.ExitCode() != 17 || !strings.Contains(r.Message(), cfg) {
		t.Errorf("RestorePlan = %q/%d %q, want RecordingMissing/17 naming %s", r.Name(), r.ExitCode(), r.Message(), cfg)
	} else {
		t.Logf("RestorePlan: exit %d %q", r.ExitCode(), r.Message())
	}
	if _, _, r := RestoreRun(ctx, c, "nope"); r.Name() != "PlanStale" || r.ExitCode() != 19 {
		t.Errorf("RestoreRun = %q/%d, want PlanStale/19", r.Name(), r.ExitCode())
	} else {
		t.Logf("RestoreRun: exit %d %q", r.ExitCode(), r.Message())
	}
}
