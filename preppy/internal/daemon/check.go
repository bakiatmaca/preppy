// SPDX-License-Identifier: GPL-2.0-or-later

// Package daemon holds preppyd's logic above the bus. check.go is the check
// the Begin and End steps of a recording use (specs/protocol tasks K-T1):
// version compatibility, FR-109 classification and the shell identity.
package daemon

import (
	"context"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
)

// Shell is what the check needs from shellclient.Client.
type Shell interface {
	Version(ctx context.Context) (uint32, *extproto.CallError)
	GetWindows(ctx context.Context) (extproto.ShellID, []map[string]dbus.Variant, *extproto.CallError)
	FillExtInfo(ctx context.Context, in *extproto.Input)
}

var _ Shell = (*shellclient.Client)(nil)

// DefaultCallTimeout bounds one Begin or End step. It is the D-Bus reference
// implementation's default reply timeout (25 s), so a hung gnome-shell does
// not block the daemon forever.
const DefaultCallTimeout = 25 * time.Second

// Error names whose meaning is "Preppy1 is not there" (docs/protocol.md §5.2 a,
// §5.3): only after them is GetExtensionInfo asked.
var preppy1Missing = map[string]bool{
	"org.freedesktop.DBus.Error.UnknownMethod":    true,
	"org.freedesktop.DBus.Error.UnknownObject":    true,
	"org.freedesktop.DBus.Error.UnknownInterface": true,
}

// Snapshot is what one step read from the extension: the shell identity and
// the validated windows of the same GetWindows reply (FR-105). The zero
// Snapshot is returned with every non-success result: no data is used then.
type Snapshot struct {
	Shell   extproto.ShellID
	Windows []extproto.Window
	// Version is the extension's Preppy1.Version (restore: PlaceWindow needs
	// extproto.MinPlaceWindowMinor).
	Version uint32
}

// Checker runs the Begin and End checks.
type Checker struct {
	shell   Shell
	selfExe string
	// MinMinor is the oldest supported extension minor version; New sets it
	// to extproto.MinExtensionMinor.
	MinMinor uint32
	// Timeout bounds the calls of one step; New sets DefaultCallTimeout.
	Timeout time.Duration
}

// New returns a Checker using shell. selfExe is the daemon's /proc/self/exe,
// shown when the extension rejects the daemon (FR-109 c).
func New(shell Shell, selfExe string) *Checker {
	return &Checker{
		shell:    shell,
		selfExe:  selfExe,
		MinMinor: extproto.MinExtensionMinor,
		Timeout:  DefaultCallTimeout,
	}
}

// Begin reads the windows and the shell identity at the start of a recording.
// A non-success result means the recording does not start.
func (c *Checker) Begin() (Snapshot, extproto.Result) {
	return c.step()
}

// End reads the windows at the end of a recording and compares the shell
// identity with begin's. A non-success result means the recording is invalid
// and no result data is produced: a different shell gives FR-109 d.
func (c *Checker) End(begin Snapshot) (Snapshot, extproto.Result) {
	end, r := c.step()
	if r.Name() != "" {
		return Snapshot{}, r
	}
	if r := extproto.CompareShell(begin.Shell, end.Shell); r.Name() != "" {
		return Snapshot{}, r
	}
	return end, extproto.Result{}
}

// step is one Begin or End read: Version, then (only if compatible)
// GetWindows and ParseWindows. A panic below becomes ExtensionFailed: the
// daemon keeps running (FR-109).
func (c *Checker) step() (snap Snapshot, r extproto.Result) {
	defer func() {
		if p := recover(); p != nil {
			snap = Snapshot{}
			r = c.classify(extproto.Input{Preppy1Err: &extproto.CallError{
				Name:    shellclient.ErrNameCallFailed,
				Message: fmt.Sprintf("preppyd: internal error: %v", p),
			}})
		}
	}()

	ctx := context.Background()
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}

	in := extproto.Input{SelfExe: c.selfExe}
	v, err := c.shell.Version(ctx)
	if err != nil {
		return Snapshot{}, c.failed(ctx, in, err)
	}
	in.Version = v
	if r := c.classify(in); r.Name() != "" {
		return Snapshot{}, r // incompatible: GetWindows is not called (AC-108a)
	}

	shell, recs, err := c.shell.GetWindows(ctx)
	if err != nil {
		return Snapshot{}, c.failed(ctx, in, err)
	}
	ws, perr := extproto.ParseWindows(v, recs)
	if perr != nil {
		// A missing or wrongly typed key rejects the whole reply (§2.3).
		return Snapshot{}, c.classify(extproto.Input{Preppy1Err: &extproto.CallError{
			Name:    shellclient.ErrNameBadReply,
			Message: perr.Error(),
		}})
	}
	return Snapshot{Shell: shell, Windows: ws, Version: v}, extproto.Result{}
}

// failed classifies a failed Preppy1 call, asking GetExtensionInfo when
// Preppy1 is not there (docs/protocol.md §5.3).
func (c *Checker) failed(ctx context.Context, in extproto.Input, err *extproto.CallError) extproto.Result {
	in.Preppy1Err = err
	if preppy1Missing[err.Name] {
		c.shell.FillExtInfo(ctx, &in)
	}
	return c.classify(in)
}

func (c *Checker) classify(in extproto.Input) extproto.Result {
	return extproto.ClassifyMin(in, c.MinMinor)
}
