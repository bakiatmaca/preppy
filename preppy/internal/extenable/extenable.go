// SPDX-License-Identifier: GPL-2.0-or-later

// Package extenable offers to enable a disabled Preppy GNOME Shell extension
// before a CLI command, with the user's consent (specs/packaging FR-409).
//
// It uses GNOME Shell's own org.gnome.Shell.Extensions API (GetExtensionInfo,
// EnableExtension), not the daemon–extension contract of docs/protocol.md.
// It never changes the command's result: every failure is either reported
// or, when nothing useful can be said, silent.
package extenable

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/godbus/dbus/v5"
)

// Extension states of GNOME Shell 51 (js/misc/extensionUtils.js; the same
// values as docs/protocol.md §5.3).
const (
	stateActive      = 1
	stateInactive    = 2
	stateInitialized = 6
)

// EnableCommand is the command a user runs to enable the extension by hand.
const EnableCommand = "gnome-extensions enable preppy@bakiatmaca.github.io"

// Default timing of Offer: how long it waits for ACTIVE after EnableExtension
// and how often it reads the state meanwhile.
const (
	DefaultWait = 5 * time.Second
	DefaultPoll = 100 * time.Millisecond
)

// Shell is org.gnome.Shell.Extensions for the extension's uuid.
type Shell interface {
	// Info is GetExtensionInfo: an empty map for an unknown uuid.
	Info(ctx context.Context) (map[string]dbus.Variant, error)
	// Enable is EnableExtension: false when GNOME Shell refused.
	Enable(ctx context.Context) (bool, error)
}

// Env is what Offer may use besides the shell.
type Env struct {
	// Interactive: stdin and stdout are terminals.
	Interactive bool
	// Yes: the command runs without questions (pprestore --yes).
	Yes bool
	// SystemCopy: a system copy of the extension is on disk.
	SystemCopy bool
	// Ask prints the question and reports whether the answer is yes.
	Ask func(question string) bool
	// Out receives "Extension enabled."; ErrOut the other messages.
	Out, ErrOut io.Writer
	// Sleep, Wait and Poll time the wait for ACTIVE; zero values use
	// time.Sleep, DefaultWait and DefaultPoll.
	Sleep func(time.Duration)
	Wait  time.Duration
	Poll  time.Duration
}

// Question is the FR-409 question.
const Question = "The preppy GNOME extension is disabled. Enable it now? [y/N] "

// Offer runs the FR-409 check. It returns when the command may go on, which
// is always: the caller runs the command whatever happened here.
func Offer(ctx context.Context, sh Shell, e Env) {
	info, err := sh.Info(ctx)
	if err != nil {
		return // GNOME Shell cannot be reached: the daemon reports it.
	}
	s, known := state(info)
	switch {
	case !known:
		if _, has := info["state"]; !has && e.SystemCopy {
			fmt.Fprintln(e.ErrOut, "preppy: the GNOME extension is installed, but GNOME Shell has not loaded it yet; log out and log back in")
		}
		return
	case s != stateInactive && s != stateInitialized:
		return
	}
	if enabled, _ := info["enabled"].Value().(bool); enabled {
		// Enabled but not running: GNOME Shell disables the extension while
		// the screen is locked. Enabling it again would change nothing; the
		// daemon reports it (ExtensionMissing, docs/protocol.md §5.3).
		return
	}
	if !e.Interactive || e.Yes || !e.Ask(Question) {
		fmt.Fprintln(e.ErrOut, "preppy: the GNOME extension is disabled; enable it with: "+EnableCommand)
		return
	}
	ok, err := sh.Enable(ctx)
	if err != nil {
		fmt.Fprintf(e.ErrOut, "preppy: could not enable the GNOME extension: %v\n", err)
		return
	}
	if !ok {
		fmt.Fprintln(e.ErrOut, "preppy: GNOME Shell refused to enable the extension")
		return
	}
	if last := waitActive(ctx, sh, e); last != "" {
		fmt.Fprintf(e.ErrOut, "preppy: the GNOME extension did not become active (state: %s)\n", last)
		return
	}
	fmt.Fprintln(e.Out, "Extension enabled.")
}

// waitActive reads the state until it is ACTIVE or the wait is over. It
// returns "" on ACTIVE, otherwise the last state it saw.
func waitActive(ctx context.Context, sh Shell, e Env) string {
	sleep, wait, poll := e.Sleep, e.Wait, e.Poll
	if sleep == nil {
		sleep = time.Sleep
	}
	if wait <= 0 {
		wait = DefaultWait
	}
	if poll <= 0 {
		poll = DefaultPoll
	}
	last := "unknown"
	for waited := time.Duration(0); ; waited += poll {
		info, err := sh.Info(ctx)
		if err == nil {
			s, known := state(info)
			if known && s == stateActive {
				return ""
			}
			last = stateName(info, s, known)
		} else {
			last = err.Error()
		}
		if waited >= wait || ctx.Err() != nil {
			return last
		}
		sleep(poll)
	}
}

// state is the integer value of info["state"] (type d). known is false
// when the key is missing or not an integer double.
func state(info map[string]dbus.Variant) (int, bool) {
	v, ok := info["state"]
	if !ok {
		return 0, false
	}
	f, ok := v.Value().(float64)
	if !ok || f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
}

// stateName describes a state for the user, with the error text of an
// ERROR state.
func stateName(info map[string]dbus.Variant, s int, known bool) string {
	if !known {
		return "unknown"
	}
	names := map[int]string{1: "ACTIVE", 2: "INACTIVE", 3: "ERROR", 4: "OUT_OF_DATE",
		5: "DOWNLOADING", 6: "INITIALIZED", 7: "DEACTIVATING", 8: "ACTIVATING", 99: "UNINSTALLED"}
	n, ok := names[s]
	if !ok {
		n = fmt.Sprint(s)
	}
	if text, _ := info["error"].Value().(string); text != "" {
		n += ": " + text
	}
	return n
}
