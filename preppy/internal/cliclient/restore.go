// SPDX-License-Identifier: GPL-2.0-or-later

package cliclient

import (
	"context"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/service"
)

// MinRestoreMinor is the oldest io.github.bakiatmaca.Preppy1 minor version
// with RestorePlan and RestoreRun as this CLI reads them (docs/protocol.md
// §4: v1.2 added the methods, v1.3 the plan record key documents; every key
// is required, §3.2).
const MinRestoreMinor uint32 = 3

// RequireRestore checks the handshake's minor version for the restore
// methods: an older daemon is DaemonIncompatible (exit 7).
func RequireRestore(minor uint32) extproto.Result {
	if minor < MinRestoreMinor {
		return extproto.DaemonIncompatible(fmt.Sprintf("preppyd interface version 1.%d, restore needs 1.%d", minor, MinRestoreMinor))
	}
	return extproto.Result{}
}

// PlanEntry is one plan record (docs/protocol.md §3.2).
type PlanEntry struct {
	Order     uint32
	AppID     string
	Action    string
	Method    string
	Command   string
	Reason    string
	Monitor   string
	Rect      [4]int32 // x, y, w, h; w = 0: size unknown
	Workspace int32
	State     []string
	// Documents are the documents given to the application: local files
	// as paths, other URIs as they are (open-documents FR-504).
	Documents []string
}

// RunResult is one result record (docs/protocol.md §3.2).
type RunResult struct {
	Order  uint32
	AppID  string
	Status string
	Detail string
}

// PlanCallTimeout bounds RestorePlan (the daemon reads the recording, asks
// the extension and DisplayConfig).
const PlanCallTimeout = 60 * time.Second

// RunTimeout is the RestoreRun call timeout for a plan: 30 s per launch
// plus 30 s (docs/protocol.md §3.2).
func RunTimeout(plan []PlanEntry) time.Duration {
	n := 0
	for _, e := range plan {
		if e.Action == "launch" {
			n++
		}
	}
	return time.Duration(n)*30*time.Second + 30*time.Second
}

// RestorePlan asks preppyd for the plan (FR-301…FR-304, FR-310).
func RestorePlan(ctx context.Context, c bus.Caller) (string, []PlanEntry, []string, extproto.Result) {
	body, err := c.Call(ctx, service.BusName, service.Path, service.Interface+".RestorePlan", 0)
	if err != nil {
		return "", nil, nil, callResult(err)
	}
	if len(body) == 3 {
		id, ok1 := body[0].(string)
		recs, ok2 := body[1].([]map[string]dbus.Variant)
		warns, ok3 := body[2].([]string)
		if ok1 && ok2 && ok3 {
			plan := make([]PlanEntry, 0, len(recs))
			for i, r := range recs {
				e, err := planEntry(r)
				if err != nil {
					return "", nil, nil, extproto.DaemonFailed(fmt.Sprintf("RestorePlan: record %d: %v", i+1, err))
				}
				plan = append(plan, e)
			}
			return id, plan, warns, extproto.Result{}
		}
	}
	return "", nil, nil, extproto.DaemonFailed(fmt.Sprintf("RestorePlan: unexpected reply %v", body))
}

// RestoreRun runs the confirmed plan (FR-305…FR-311). The caller bounds ctx
// with RunTimeout.
func RestoreRun(ctx context.Context, c bus.Caller, planID string) ([]RunResult, []string, extproto.Result) {
	body, err := c.Call(ctx, service.BusName, service.Path, service.Interface+".RestoreRun", 0, planID)
	if err != nil {
		return nil, nil, callResult(err)
	}
	if len(body) == 2 {
		recs, ok1 := body[0].([]map[string]dbus.Variant)
		warns, ok2 := body[1].([]string)
		if ok1 && ok2 {
			out := make([]RunResult, 0, len(recs))
			for i, r := range recs {
				var x RunResult
				err := firstErr(
					get(r, "order", &x.Order), get(r, "app_id", &x.AppID),
					get(r, "status", &x.Status), get(r, "detail", &x.Detail))
				if err != nil {
					return nil, nil, extproto.DaemonFailed(fmt.Sprintf("RestoreRun: record %d: %v", i+1, err))
				}
				out = append(out, x)
			}
			return out, warns, extproto.Result{}
		}
	}
	return nil, nil, extproto.DaemonFailed(fmt.Sprintf("RestoreRun: unexpected reply %v", body))
}

// planEntry reads a plan record: every key is required with its type;
// unknown keys are ignored (docs/protocol.md §3.2).
func planEntry(r map[string]dbus.Variant) (PlanEntry, error) {
	var e PlanEntry
	err := firstErr(
		get(r, "order", &e.Order), get(r, "app_id", &e.AppID), get(r, "action", &e.Action),
		get(r, "method", &e.Method), get(r, "command", &e.Command), get(r, "reason", &e.Reason),
		get(r, "monitor", &e.Monitor), get(r, "workspace", &e.Workspace), get(r, "state", &e.State),
		get(r, "documents", &e.Documents))
	if err != nil {
		return PlanEntry{}, err
	}
	v, ok := r["rect"]
	if !ok {
		return PlanEntry{}, fmt.Errorf("no rect")
	}
	if v.Signature().String() != "(iiii)" {
		return PlanEntry{}, fmt.Errorf("rect type %s, expected (iiii)", v.Signature())
	}
	// A struct arrives from the bus as []any.
	vals, ok := v.Value().([]any)
	if !ok || len(vals) != 4 {
		return PlanEntry{}, fmt.Errorf("could not read rect: %v", v.Value())
	}
	for i, x := range vals {
		n, ok := x.(int32)
		if !ok {
			return PlanEntry{}, fmt.Errorf("could not read rect: %v", v.Value())
		}
		e.Rect[i] = n
	}
	return e, nil
}

// get stores r[key] in dst; the key must exist and have dst's type.
func get[T any](r map[string]dbus.Variant, key string, dst *T) error {
	v, ok := r[key]
	if !ok {
		return fmt.Errorf("no %s", key)
	}
	x, ok := v.Value().(T)
	if !ok {
		return fmt.Errorf("%s type %s", key, v.Signature())
	}
	*dst = x
	return nil
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
