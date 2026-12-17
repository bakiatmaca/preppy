// SPDX-License-Identifier: GPL-2.0-or-later

package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// AccessDenied is the error of a call from a peer that may not use the
// methods (docs/protocol.md §3.3).
const AccessDenied = "org.freedesktop.DBus.Error.AccessDenied"

// callerTimeout bounds the bus daemon calls of the caller check.
const callerTimeout = 5 * time.Second

// peer is what the caller check asks the bus daemon about a sender.
type peer interface {
	UnixUser(ctx context.Context, sender string) (uint32, error)
	ProcessID(ctx context.Context, sender string) (uint32, error)
}

// busPeer asks org.freedesktop.DBus.
type busPeer struct{ conn *dbus.Conn }

func (b busPeer) UnixUser(ctx context.Context, sender string) (uint32, error) {
	var v uint32
	err := b.conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixUser", 0, sender).Store(&v)
	return v, err
}

func (b busPeer) ProcessID(ctx context.Context, sender string) (uint32, error) {
	var v uint32
	err := b.conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixProcessID", 0, sender).Store(&v)
	return v, err
}

// callerCheck decides who may call the methods (security audit V-01, P-03;
// docs/protocol.md §3.3): a peer of the daemon's own user that is not in a
// Flatpak sandbox. It is not a boundary against unsandboxed code of the same
// user, which can do what the daemon does anyway; it keeps sandboxed apps
// that were given session-bus access from restoring or reading the session.
type callerCheck struct {
	peer peer
	uid  uint32
	// stat is os.Stat; tests replace it.
	stat func(string) (fs.FileInfo, error)
}

func newCallerCheck(conn *dbus.Conn) *callerCheck {
	return &callerCheck{peer: busPeer{conn}, uid: uint32(os.Getuid()), stat: os.Stat}
}

// check returns nil if sender may call, otherwise an AccessDenied error.
// The reason is not sent to the peer.
func (c *callerCheck) check(sender dbus.Sender) *dbus.Error {
	_, err := c.allow(sender)
	return err
}

// allow is check that also returns the caller's process id.
func (c *callerCheck) allow(sender dbus.Sender) (uint32, *dbus.Error) {
	pid, err := c.inspect(string(sender))
	if err != nil {
		return 0, &dbus.Error{Name: AccessDenied, Body: []any{"caller is not allowed"}}
	}
	return pid, nil
}

// inspect returns the process id of sender, or why it may not call.
func (c *callerCheck) inspect(sender string) (uint32, error) {
	if sender == "" {
		return 0, errors.New("no sender")
	}
	ctx, cancel := context.WithTimeout(context.Background(), callerTimeout)
	defer cancel()
	uid, err := c.peer.UnixUser(ctx, sender)
	if err != nil {
		return 0, fmt.Errorf("unix user: %w", err)
	}
	if uid != c.uid {
		return 0, fmt.Errorf("uid %d is not %d", uid, c.uid)
	}
	pid, err := c.peer.ProcessID(ctx, sender)
	if err != nil {
		return 0, fmt.Errorf("process id: %w", err)
	}
	// A Flatpak app, and the xdg-dbus-proxy that carries its bus traffic,
	// see /.flatpak-info in their root (the check xdg-desktop-portal uses).
	// If the root cannot be read, the caller is not trusted either.
	_, err = c.stat("/proc/" + strconv.FormatUint(uint64(pid), 10) + "/root/.flatpak-info")
	switch {
	case err == nil:
		return 0, errors.New("sandboxed (Flatpak)")
	case !errors.Is(err, fs.ErrNotExist):
		return 0, fmt.Errorf("cannot inspect caller: %w", err)
	}
	return pid, nil
}

// planOwner binds the last plan id to the connection that asked for it:
// RestoreRun is accepted only from that connection (V-01).
type planOwner struct {
	mu     sync.Mutex
	id     string
	sender dbus.Sender
}

func (p *planOwner) set(id string, sender dbus.Sender) {
	p.mu.Lock()
	p.id, p.sender = id, sender
	p.mu.Unlock()
}

func (p *planOwner) owns(id string, sender dbus.Sender) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return id != "" && p.id == id && p.sender == sender
}
