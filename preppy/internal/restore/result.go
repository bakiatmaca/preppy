// SPDX-License-Identifier: GPL-2.0-or-later

package restore

import "github.com/godbus/dbus/v5"

// Status is a window's restore result (docs/protocol.md §3.2 "status",
// FR-307).
type Status string

const (
	StatusPlaced       Status = "placed"
	StatusPartial      Status = "partial"
	StatusNotPlaced    Status = "not_placed"
	StatusNotOpened    Status = "not_opened"
	StatusLaunchFailed Status = "launch_failed"
	StatusSkipped      Status = "skipped"
	StatusAlreadyOpen  Status = "already_open"
)

// Result is one plan entry's result.
type Result struct {
	Order  int
	AppID  string
	Status Status
	// Detail is for the user: the error, the fields that did not hold.
	Detail string
}

// NewResult is the result of e before it runs: its order and AppID.
func NewResult(e Entry) Result {
	r := Result{Order: e.Window.Order}
	if e.Window.AppID != nil {
		r.AppID = *e.Window.AppID
	}
	return r
}

// ResultRecords turns results into docs/protocol.md §3.2 result records.
func ResultRecords(rs []Result) []map[string]dbus.Variant {
	out := make([]map[string]dbus.Variant, 0, len(rs))
	for _, r := range rs {
		out = append(out, map[string]dbus.Variant{
			"order":  dbus.MakeVariant(uint32(r.Order)),
			"app_id": dbus.MakeVariant(r.AppID),
			"status": dbus.MakeVariant(string(r.Status)),
			"detail": dbus.MakeVariant(r.Detail),
		})
	}
	return out
}
