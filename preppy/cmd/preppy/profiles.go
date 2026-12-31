// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/bakiatmaca/preppy/preppy/internal/autostart"
	"github.com/bakiatmaca/preppy/preppy/internal/cliclient"
	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/record"
)

// profileOK refuses an invalid profile name (specs/profiles FR-601) before
// anything else is done.
func profileOK(name string, errOut io.Writer) (code int, ok bool) {
	if record.ValidProfile(name) {
		return 0, true
	}
	return fail(errOut, extproto.ProfileInvalid(record.ProfileNameError(name))), false
}

// profilesCmd is preppy profiles (FR-606). It needs no daemon.
func profilesCmd(out, errOut io.Writer) int {
	ps, err := record.Profiles(os.Getenv)
	if err != nil {
		fmt.Fprintln(errOut, "preppy:", clean(err.Error()))
		return 1
	}
	if len(ps) == 0 {
		fmt.Fprintln(out, "No profiles.")
		return 0
	}
	// An unreadable setting adds no mark and no message: the list is the
	// same as without autostart (specs/autostart-profile FR-1110).
	auto, _, _ := autostart.Load(os.Getenv)
	fmt.Fprint(out, profileList(ps, false, auto))
	return 0
}

// profileList is the list of FR-606, one line per profile; numbered when the
// user chooses from it. The profile auto, if not "", is marked as the
// autostart profile (specs/autostart-profile FR-1110).
func profileList(ps []record.Profile, numbered bool, auto string) string {
	width := 0
	for _, p := range ps {
		width = max(width, len(p.Name))
	}
	var b strings.Builder
	b.WriteString("Profiles:\n")
	for i, p := range ps {
		b.WriteString("  ")
		if numbered {
			fmt.Fprintf(&b, "%*d. ", len(strconv.Itoa(len(ps))), i+1)
		}
		fmt.Fprintf(&b, "%-*s  %s  ", width, p.Name, p.Modified.Local().Format("2006-01-02 15:04"))
		if p.Err != nil {
			b.WriteString("unreadable")
		} else {
			fmt.Fprintf(&b, "%d window(s)", p.Windows)
		}
		if auto != "" && p.Name == auto {
			b.WriteString("  (autostart)")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// chooseProfile is the profile of a restore without a name (FR-605): the
// only one; with several, the answer of the user, or with yes the default
// one. Without any it is the default one: the daemon then says that there is
// no recording. ok is false if the command ends here with code.
func chooseProfile(yes bool, in io.Reader, out, errOut io.Writer) (name string, code int, ok bool) {
	ps, err := record.Profiles(os.Getenv)
	if err != nil {
		fmt.Fprintln(errOut, "preppy:", clean(err.Error()))
		return "", 1, false
	}
	switch len(ps) {
	case 0:
		return record.DefaultProfile, 0, true
	case 1:
		return ps[0].Name, 0, true
	}
	hasDefault := ps[0].Name == record.DefaultProfile
	if yes {
		if hasDefault {
			return record.DefaultProfile, 0, true
		}
		names := make([]string, len(ps))
		for i, p := range ps {
			names[i] = p.Name
		}
		return "", fail(errOut, extproto.RecordingMissing("no default profile; name one of: "+strings.Join(names, ", "))), false
	}

	fmt.Fprint(out, profileList(ps, true, ""))
	enter := "cancel"
	if hasDefault {
		enter = record.DefaultProfile
	}
	for {
		fmt.Fprintf(out, "Select a profile [1-%d or name, Enter = %s]: ", len(ps), enter)
		line, eof := readLine(in)
		answer := strings.TrimSpace(line)
		if answer == "" && hasDefault && !eof {
			return record.DefaultProfile, 0, true
		}
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(ps) {
			return ps[n-1].Name, 0, true
		}
		for _, p := range ps {
			if p.Name == answer {
				return p.Name, 0, true
			}
		}
		if eof {
			fmt.Fprintln(out) // end the question line
		}
		if eof || answer == "" {
			fmt.Fprintln(out, "Cancelled")
			return "", 0, false
		}
		fmt.Fprintf(out, "Not in the list: %s\n", clean(answer))
	}
}

// overwriteOK asks before an existing named profile is replaced (FR-603).
// The default profile is replaced without a question.
func overwriteOK(name string, in io.Reader, out, errOut io.Writer) (code int, ok bool) {
	if name == record.DefaultProfile {
		return 0, true
	}
	p, err := record.ProfilePath(os.Getenv, name)
	if err == nil {
		_, err = os.Lstat(p)
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return 0, true
	case err != nil:
		fmt.Fprintln(errOut, "preppy:", clean(err.Error()))
		return 1, false
	}
	if !ask(fmt.Sprintf("Profile %s already exists. Overwrite? [y/N] ", name), in, out) {
		fmt.Fprintln(out, "Cancelled")
		return 0, false
	}
	return 0, true
}

// stopOpts are the arguments of preppy save stop.
type stopOpts struct {
	profile string
	yes     bool
}

// stopArgs reads [<name>] [--yes], each at most once, in any order.
func stopArgs(args []string) (stopOpts, bool) {
	o := stopOpts{profile: record.DefaultProfile}
	named := false
	for _, a := range args {
		switch {
		case a == "--yes" && !o.yes:
			o.yes = true
		case !strings.HasPrefix(a, "-") && !named:
			o.profile, named = a, true
		default:
			return o, false
		}
	}
	return o, true
}

// saveStop is preppy save stop (specs/record FR-216, specs/profiles FR-603).
// The overwrite question comes before RecordStopProfile, so after "no" the
// recording is still open.
func saveStop(o stopOpts, in io.Reader, out, errOut io.Writer, connect func() (session, error)) int {
	if code, ok := profileOK(o.profile, errOut); !ok {
		return code
	}
	return withSession(errOut, connect, func(ctx context.Context, s session, minor uint32) int {
		if r := cliclient.RequireProfiles(minor); r.Name() != "" {
			return fail(errOut, r)
		}
		if !o.yes {
			if code, ok := overwriteOK(o.profile, in, out, errOut); !ok {
				return code
			}
		}
		ctx, cancel := context.WithTimeout(ctx, recordTimeout)
		defer cancel()
		res, r := cliclient.RecordStop(ctx, s.caller(), o.profile)
		if r.Name() != "" {
			return fail(errOut, r)
		}
		for _, w := range res.Warnings {
			fmt.Fprintln(errOut, "preppy: warning:", clean(w))
		}
		fmt.Fprintf(out, "Recording written: %s (%d window(s))\n", clean(res.Path), res.Windows)
		return 0
	})
}
