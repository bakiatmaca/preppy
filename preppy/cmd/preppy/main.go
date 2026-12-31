// SPDX-License-Identifier: GPL-2.0-or-later

// Command preppy is the command-line client of the preppy session restore tool.
//
//	preppy               check that preppyd runs and speaks this CLI's protocol
//	preppy --version     print the version and exit
//	preppy save start    start a recording (Start, specs/record FR-216)
//	preppy save stop [<name>] [--yes]
//	                     finish it and write the recording file of a profile
//	                     (Stop, specs/profiles)
//	preppy save cancel   discard the open recording (specs/record FR-220)
//	preppy save forget [<name>]
//	                     remove the recording file (security audit P-04)
//	ppsave start|stop|cancel|forget
//	                     the same as preppy save ... (a link to preppy)
//	preppy profiles      list the profiles (specs/profiles)
//	preppy restore [<name>] [--dry-run] [--yes]
//	                     show the restore plan, ask, run it (specs/restore)
//	pprestore [...]      the same as preppy restore [...] (a link to preppy)
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/autostart"
	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/cliclient"
	"github.com/bakiatmaca/preppy/preppy/internal/extdirs"
	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
	"github.com/bakiatmaca/preppy/preppy/internal/version"
)

const (
	// handshakeTimeout bounds the version handshake with preppyd.
	handshakeTimeout = 10 * time.Second
	// recordTimeout bounds a record call: the daemon's End check, monitor
	// and Nautilus reads have 25 s each (daemon.DefaultCallTimeout).
	recordTimeout = 90 * time.Second
	// exitUsage is sysexits' EX_USAGE: no result of docs/protocol.md §5.2
	// uses it.
	exitUsage = 64
)

const usage = `usage:
  preppy                 checks that preppyd is running and its version
  preppy --version       prints the version
  preppy save start      starts a recording (shortcut: ppsave start)
  preppy save stop [<name>] [--yes]
                         finishes the recording and writes it to a profile
                         (shortcut: ppsave stop)
                         --yes:     overwrites an existing profile without asking
  preppy save cancel     discards the recording without writing it (shortcut: ppsave cancel)
  preppy save forget [<name>]
                         removes the recording of a profile (shortcut: ppsave forget)
  preppy profiles        lists the profiles
  preppy restore [<name>] [--dry-run] [--yes]
                         restores a profile (shortcut: pprestore)
                         --dry-run: only shows the plan
                         --yes:     does not ask for a profile or for confirmation
Without <name>: save uses the profile "default"; restore asks if there are several.
`

// session is a connection to preppyd.
type session interface {
	handshake(ctx context.Context) (uint32, extproto.Result)
	caller() bus.Caller
	close()
}

type busSession struct{ conn *dbus.Conn }

func (s busSession) handshake(ctx context.Context) (uint32, extproto.Result) {
	return cliclient.Handshake(ctx, s.conn)
}
func (s busSession) caller() bus.Caller { return bus.ConnCaller{Conn: s.conn} }
func (s busSession) close()             { s.conn.Close() }

func connect() (session, error) {
	conn, err := bus.ConnectSession()
	if err != nil {
		return nil, err
	}
	return busSession{conn}, nil
}

func main() {
	os.Exit(cli(os.Args, os.Stdin, os.Stdout, os.Stderr, connect))
}

func run(w io.Writer) error {
	_, err := fmt.Fprintf(w, "preppy %s\n", version.Version)
	return err
}

// cli runs one command and returns the exit code. Called as ppsave, it is
// preppy save; called as pprestore, preppy restore. Messages always start
// with "preppy:", so the links and the long forms print the same bytes
// (AC-216, AC-309). in is read only for the questions of save stop and
// restore.
func cli(argv []string, in io.Reader, out, errOut io.Writer, connect func() (session, error)) int {
	args := argv[1:]
	switch filepath.Base(argv[0]) {
	case "ppsave":
		args = append([]string{"save"}, args...)
	case "pprestore":
		args = append([]string{"restore"}, args...)
	}
	if len(args) > 0 && args[0] == "restore" {
		if opts, ok := restoreFlags(args[1:]); ok {
			if opts.named {
				if code, ok := profileOK(opts.profile, errOut); !ok {
					return code
				}
			}
			warnShadow(errOut)
			extensionOffer(opts.yes, in, out, errOut)
			return restoreCmd(opts, in, out, errOut, connect)
		}
		fmt.Fprint(errOut, usage)
		return exitUsage
	}
	switch {
	case len(args) == 1 && args[0] == "--version":
		if err := run(out); err != nil {
			fmt.Fprintln(errOut, "preppy:", err)
			return 1
		}
		return 0
	case len(args) == 0:
		warnShadow(errOut)
		return withSession(errOut, connect, func(context.Context, session, uint32) int { return 0 })
	case len(args) == 2 && args[0] == "save" && args[1] == "start":
		warnShadow(errOut)
		extensionOffer(false, in, out, errOut)
		return withRecord(errOut, connect, func(ctx context.Context, s session) int {
			if r := cliclient.RecordStart(ctx, s.caller()); r.Name() != "" {
				return fail(errOut, r)
			}
			fmt.Fprintln(out, "Recording started. Open your applications, then: ppsave stop")
			return 0
		})
	case len(args) == 2 && args[0] == "save" && args[1] == "cancel":
		return withSession(errOut, connect, func(ctx context.Context, s session, minor uint32) int {
			if r := cliclient.RequireCancel(minor); r.Name() != "" {
				return fail(errOut, r)
			}
			ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
			defer cancel()
			if r := cliclient.RecordCancel(ctx, s.caller()); r.Name() != "" {
				return fail(errOut, r)
			}
			fmt.Fprintln(out, "Recording discarded.")
			return 0
		})
	case len(args) == 1 && args[0] == "profiles":
		return profilesCmd(out, errOut)
	case (len(args) == 2 || len(args) == 3) && args[0] == "save" && args[1] == "forget":
		profile := record.DefaultProfile
		if len(args) == 3 {
			profile = args[2]
		}
		return forget(profile, out, errOut, os.Getenv)
	case len(args) >= 2 && args[0] == "save" && args[1] == "stop":
		if o, ok := stopArgs(args[2:]); ok {
			return saveStop(o, in, out, errOut, connect)
		}
	}
	fmt.Fprint(errOut, usage)
	return exitUsage
}

// forget removes the recording file of a profile (security audit P-04,
// specs/profiles FR-607). It needs no daemon: the file is the user's own.
func forget(profile string, out, errOut io.Writer, getenv func(string) string) int {
	if code, ok := profileOK(profile, errOut); !ok {
		return code
	}
	removed, err := record.ForgetProfile(getenv, profile)
	for _, p := range removed {
		fmt.Fprintf(out, "Recording removed: %s\n", clean(p))
	}
	if err != nil {
		fmt.Fprintln(errOut, "preppy:", clean(err.Error()))
		return 1
	}
	if len(removed) == 0 {
		fmt.Fprintln(out, "No recording to remove.")
	}
	// The autostart profile is gone: autostart is off for good, also when
	// there was no file (specs/autostart-profile FR-1104).
	cleared, err := autostart.ClearFor(getenv, profile)
	if err != nil {
		fmt.Fprintln(errOut, "preppy: autostart:", clean(err.Error()))
		return 1
	}
	if cleared {
		fmt.Fprintln(out, "Autostart turned off.")
	}
	return 0
}

// withSession connects, runs the version handshake (FR-110) and then f.
func withSession(errOut io.Writer, connect func() (session, error), f func(context.Context, session, uint32) int) int {
	s, err := connect()
	if err != nil {
		fmt.Fprintln(errOut, "preppy:", err)
		return 1
	}
	defer s.close()
	ctx, cancel := context.WithTimeout(context.Background(), handshakeTimeout)
	minor, r := s.handshake(ctx)
	cancel()
	if r.Name() != "" {
		return fail(errOut, r)
	}
	return f(context.Background(), s, minor)
}

// withRecord is withSession for RecordStart: it also requires the daemon's
// v1.1 (docs/protocol.md §4).
func withRecord(errOut io.Writer, connect func() (session, error), f func(context.Context, session) int) int {
	return withSession(errOut, connect, func(ctx context.Context, s session, minor uint32) int {
		if r := cliclient.RequireRecord(minor); r.Name() != "" {
			return fail(errOut, r)
		}
		ctx, cancel := context.WithTimeout(ctx, recordTimeout)
		defer cancel()
		return f(ctx, s)
	})
}

// extensionShadow reports a user copy of the extension that hides the
// system copy (specs/packaging FR-408). Tests replace it.
var extensionShadow = func() (extdirs.Shadow, bool) {
	return extdirs.Find(os.DirFS("/"), os.Getenv, shellclient.ExtensionUUID)
}

// warnShadow prints the FR-408 warning before preppy, ppsave start and
// pprestore run; it does not change their result or exit code.
func warnShadow(errOut io.Writer) {
	if s, ok := extensionShadow(); ok {
		fmt.Fprintf(errOut, "preppy: warning: the user copy of the extension (%s) shadows the packaged system copy (%s); GNOME Shell loads the user copy. Remove it, then log out and log back in: rm -r %s\n", s.User, s.System, s.User)
	}
}

func fail(errOut io.Writer, r extproto.Result) int {
	fmt.Fprintln(errOut, "preppy:", clean(r.Message()))
	return r.ExitCode()
}
