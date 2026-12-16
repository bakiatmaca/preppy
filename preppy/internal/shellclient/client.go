// SPDX-License-Identifier: GPL-2.0-or-later

// Package shellclient makes the daemon's calls to the Preppy GNOME Shell
// extension and to GNOME Shell (docs/protocol.md §2, §4, §5.3), and turns
// their errors into extproto.CallError values for extproto.Classify. It does
// not validate window records: that is extproto.ParseWindows.
package shellclient

import (
	"context"
	"errors"
	"fmt"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
)

// Bus names, paths and interfaces of docs/protocol.md §1, §2 and §5.3.
const (
	ShellBusName = "org.gnome.Shell"

	ExtensionPath      dbus.ObjectPath = "/org/gnome/Shell/Extensions/Preppy"
	ExtensionInterface                 = "org.gnome.Shell.Extensions.Preppy1"

	ShellPath                dbus.ObjectPath = "/org/gnome/Shell"
	ShellExtensionsInterface                 = "org.gnome.Shell.Extensions"
	ExtensionUUID                            = "preppy@bakiatmaca.github.io"

	propertiesGet          = "org.freedesktop.DBus.Properties.Get"
	methodGetWindows       = ExtensionInterface + ".GetWindows"
	methodPlaceWindow      = ExtensionInterface + ".PlaceWindow"
	methodGetExtensionInfo = ShellExtensionsInterface + ".GetExtensionInfo"
)

// Error names the client gives to failures that are not D-Bus error replies.
// Both are standard D-Bus names; extproto.Classify turns them into
// ExtensionFailed with the name and the message.
const (
	// ErrNameBadReply: the reply's signature or value types differ from the
	// protocol's.
	ErrNameBadReply = "org.freedesktop.DBus.Error.InvalidSignature"
	// ErrNameCallFailed: the call failed without an error reply (e.g. the
	// connection closed or the context ended).
	ErrNameCallFailed = "org.freedesktop.DBus.Error.Failed"
)

// Caller makes one method call on an object of org.gnome.Shell and returns
// the reply body. A D-Bus error reply is returned as a dbus.Error.
type Caller interface {
	Call(ctx context.Context, path dbus.ObjectPath, method string, args ...any) ([]any, error)
}

// busCaller is the Caller over a godbus connection. Each call goes to the
// unique name of the verified owner of org.gnome.Shell (ownerCheck), not to
// the well-known name, so the owner cannot change between check and call.
type busCaller struct {
	conn  *dbus.Conn
	owner *ownerCheck
}

func (b busCaller) Call(ctx context.Context, path dbus.ObjectPath, method string, args ...any) ([]any, error) {
	dest, err := b.owner.owner(ctx, b.conn)
	if err != nil {
		return nil, err
	}
	call := b.conn.Object(dest, path).CallWithContext(ctx, method, 0, args...)
	if call.Err != nil {
		return nil, call.Err
	}
	return call.Body, nil
}

// Client is the daemon's client of the extension and of GNOME Shell.
type Client struct{ c Caller }

// New returns a Client calling org.gnome.Shell on conn.
func New(conn *dbus.Conn) *Client {
	return &Client{busCaller{conn, &ownerCheck{proc: osProc{}}}}
}

// NewWithCaller returns a Client using c (tests use a fake Caller).
func NewWithCaller(c Caller) *Client { return &Client{c} }

// Version reads Preppy1.Version with Properties.Get (docs/protocol.md §4).
func (cl *Client) Version(ctx context.Context) (uint32, *extproto.CallError) {
	body, err := cl.c.Call(ctx, ExtensionPath, propertiesGet, ExtensionInterface, "Version")
	if err != nil {
		return 0, callError(err)
	}
	if len(body) == 1 {
		if v, ok := body[0].(dbus.Variant); ok {
			if n, ok := v.Value().(uint32); ok {
				return n, nil
			}
		}
	}
	return 0, badReply("Properties.Get Version", body, "v holding u")
}

// GetWindows calls Preppy1.GetWindows and returns the shell identity and the
// raw window records (docs/protocol.md §2.1, §2.3). The records are not
// validated here; pass them to extproto.ParseWindows.
func (cl *Client) GetWindows(ctx context.Context) (extproto.ShellID, []map[string]dbus.Variant, *extproto.CallError) {
	body, err := cl.c.Call(ctx, ExtensionPath, methodGetWindows)
	if err != nil {
		return extproto.ShellID{}, nil, callError(err)
	}
	if len(body) == 2 {
		shell, ok1 := body[0].([]any)
		recs, ok2 := body[1].([]map[string]dbus.Variant)
		if ok1 && ok2 && len(shell) == 2 {
			pid, ok1 := shell[0].(uint32)
			start, ok2 := shell[1].(uint64)
			if ok1 && ok2 {
				return extproto.ShellID{PID: pid, StartTime: start}, recs, nil
			}
		}
	}
	return extproto.ShellID{}, nil, badReply("GetWindows", body, "(ut)aa{sv}")
}

// shellArg is the (ut) shell argument of PlaceWindow.
type shellArg struct {
	PID       uint32
	StartTime uint64
}

// PlaceWindow calls Preppy1.PlaceWindow (extension 1.1, docs/protocol.md
// §2.1, §2.6) and returns not_applied. Pass errors to
// extproto.ClassifyPlaceError.
func (cl *Client) PlaceWindow(ctx context.Context, shell extproto.ShellID, id string, placement map[string]dbus.Variant) ([]string, *extproto.CallError) {
	body, err := cl.c.Call(ctx, ExtensionPath, methodPlaceWindow, shellArg{shell.PID, shell.StartTime}, id, placement)
	if err != nil {
		return nil, callError(err)
	}
	if len(body) == 1 {
		if na, ok := body[0].([]string); ok {
			return na, nil
		}
	}
	return nil, badReply("PlaceWindow", body, "as")
}

// ExtensionInfo calls org.gnome.Shell.Extensions.GetExtensionInfo for the
// extension's uuid (docs/protocol.md §5.3). An unknown uuid gives an empty
// map, not an error. When the query fails the error is never nil.
func (cl *Client) ExtensionInfo(ctx context.Context) (map[string]dbus.Variant, *extproto.CallError) {
	body, err := cl.c.Call(ctx, ShellPath, methodGetExtensionInfo, ExtensionUUID)
	if err != nil {
		return nil, callError(err)
	}
	if len(body) == 1 {
		if info, ok := body[0].(map[string]dbus.Variant); ok {
			return info, nil
		}
	}
	return nil, badReply("GetExtensionInfo", body, "a{sv}")
}

// FillExtInfo asks GetExtensionInfo and stores the result in in: ExtInfo on
// success, ExtInfoErr on any failure (ExtInfo is then nil). Callers use it
// only when in.Preppy1Err is UnknownMethod, UnknownObject or
// UnknownInterface (docs/protocol.md §5.3).
func (cl *Client) FillExtInfo(ctx context.Context, in *extproto.Input) {
	in.ExtInfo, in.ExtInfoErr = cl.ExtensionInfo(ctx)
	if in.ExtInfoErr != nil {
		in.ExtInfo = nil
	}
}

// callError turns a call's error into a CallError. A D-Bus error reply keeps
// its name and its message (the first body value, when it is a string).
func callError(err error) *extproto.CallError {
	var de dbus.Error
	var dp *dbus.Error
	switch {
	case errors.As(err, &de):
	case errors.As(err, &dp) && dp != nil:
		de = *dp
	default:
		return &extproto.CallError{Name: ErrNameCallFailed, Message: "preppyd: " + err.Error()}
	}
	ce := &extproto.CallError{Name: de.Name}
	if len(de.Body) > 0 {
		if s, ok := de.Body[0].(string); ok {
			ce.Message = s
		}
	}
	return ce
}

// badReply describes a reply whose shape differs from the protocol's.
func badReply(call string, body []any, want string) *extproto.CallError {
	return &extproto.CallError{
		Name:    ErrNameBadReply,
		Message: fmt.Sprintf("%s: unexpected reply signature %q, want %q", call, bodySignature(body), want),
	}
}

// bodySignature is the D-Bus signature of body, or "?" if it has none.
func bodySignature(body []any) (sig string) {
	defer func() {
		if recover() != nil {
			sig = "?"
		}
	}()
	return dbus.SignatureOf(body...).String()
}
