// SPDX-License-Identifier: GPL-2.0-or-later
//go:build devtools

// --dump-windows writes the extension's GetWindows records as JSON, one
// object per window, for the nested-shell tests (specs/restore T-312). Only
// in binaries built with -tags devtools; not part of the D-Bus contract or
// the CLI.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
)

func init() {
	devFlags["--dump-windows"] = dumpWindowsMain
}

// dumpedWindow is one window of --dump-windows. Workspace -1 and Monitor ""
// are the "absent" values.
type dumpedWindow struct {
	ID              string   `json:"id"`
	StableSequence  uint32   `json:"stable_sequence"`
	AppID           string   `json:"app_id"`
	Normal          bool     `json:"normal"`
	TransientFor    string   `json:"transient_for"`
	FrameRect       [4]int32 `json:"frame_rect"`
	Monitor         string   `json:"monitor"`
	Workspace       int32    `json:"workspace"`
	OnAllWorkspaces bool     `json:"on_all_workspaces"`
	MaximizeFlags   uint32   `json:"maximize_flags"`
	Fullscreen      bool     `json:"fullscreen"`
	Minimized       bool     `json:"minimized"`
	Above           bool     `json:"above"`
	StackingIndex   uint32   `json:"stacking_index"`
	HasFocus        bool     `json:"has_focus"`
}

func dumpWindowsMain() int {
	conn, err := bus.ConnectSession()
	if err != nil {
		fmt.Fprintln(os.Stderr, "preppyd:", err)
		return 1
	}
	defer conn.Close()
	if err := dumpWindows(os.Stdout, shellclient.New(conn)); err != nil {
		fmt.Fprintln(os.Stderr, "preppyd:", err)
		return 1
	}
	return 0
}

type windowsShell interface {
	Version(context.Context) (uint32, *extproto.CallError)
	GetWindows(context.Context) (extproto.ShellID, []map[string]dbus.Variant, *extproto.CallError)
}

func dumpWindows(w io.Writer, shell windowsShell) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	minor, cerr := shell.Version(ctx)
	if cerr != nil {
		return fmt.Errorf("Version: %s: %s", cerr.Name, cerr.Message)
	}
	_, recs, cerr := shell.GetWindows(ctx)
	if cerr != nil {
		return fmt.Errorf("GetWindows: %s: %s", cerr.Name, cerr.Message)
	}
	ws, err := extproto.ParseWindows(minor, recs)
	if err != nil {
		return err
	}
	out := make([]dumpedWindow, 0, len(ws))
	for _, x := range ws {
		d := dumpedWindow{
			ID: x.ID, StableSequence: x.StableSequence, Normal: x.WindowType == extproto.WindowTypeNormal,
			FrameRect:       [4]int32{x.FrameRect.X, x.FrameRect.Y, x.FrameRect.W, x.FrameRect.H},
			Workspace:       -1,
			OnAllWorkspaces: x.OnAllWorkspaces, MaximizeFlags: uint32(x.MaximizeFlags),
			Fullscreen: x.Fullscreen, Minimized: x.Minimized, Above: x.Above,
			StackingIndex: x.StackingIndex, HasFocus: x.HasFocus,
		}
		d.AppID, _ = x.AppID()
		d.TransientFor, _ = x.TransientFor()
		if m, ok := x.Monitor(); ok {
			d.Monitor = m.Connector
		}
		if i, ok := x.Workspace(); ok {
			d.Workspace = i
		}
		out = append(out, d)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", " ")
	return enc.Encode(out)
}
