// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/bakiatmaca/preppy/preppy/internal/cliclient"
)

// restoreOpts are the arguments of preppy restore. named is false without a
// profile name: the profile is then chosen (specs/profiles FR-605).
type restoreOpts struct {
	dryRun, yes bool
	profile     string
	named       bool
}

// restoreFlags reads [<name>], --dry-run and --yes, each at most once, in any
// order; anything else is a usage error.
func restoreFlags(args []string) (restoreOpts, bool) {
	var o restoreOpts
	for _, a := range args {
		switch {
		case a == "--dry-run" && !o.dryRun:
			o.dryRun = true
		case a == "--yes" && !o.yes:
			o.yes = true
		case !strings.HasPrefix(a, "-") && !o.named:
			o.profile, o.named = a, true
		default:
			return o, false
		}
	}
	return o, true
}

// restoreCmd is preppy restore (specs/restore FR-304, FR-309; specs/profiles
// FR-604, FR-605): the profile is chosen if it was not named, then the plan and
// the pre-check report at once on stdout, then "Continue? [y/N]". Only "y"
// or "yes" (any case) goes on; anything else, an empty answer and EOF cancel
// with exit 0 and RestoreRun is not called. --dry-run stops after the report, --yes
// does not ask.
func restoreCmd(o restoreOpts, in io.Reader, out, errOut io.Writer, connect func() (session, error)) int {
	return withSession(errOut, connect, func(ctx context.Context, s session, minor uint32) int {
		if r := cliclient.RequireProfiles(minor); r.Name() != "" {
			return fail(errOut, r)
		}
		profile := o.profile
		if !o.named {
			name, code, ok := chooseProfile(o.yes, in, out, errOut)
			if !ok {
				return code
			}
			profile = name
		}
		pctx, cancel := context.WithTimeout(ctx, cliclient.PlanCallTimeout)
		id, plan, warns, r := cliclient.RestorePlan(pctx, s.caller(), profile)
		cancel()
		if r.Name() != "" {
			return fail(errOut, r)
		}
		fmt.Fprintf(out, "Profile: %s\n", profile)
		fmt.Fprint(out, planReport(plan, warns))
		if o.dryRun {
			return 0
		}
		if launches(plan) == 0 {
			fmt.Fprintln(out, "No applications to launch.")
			return 0
		}
		if !o.yes {
			fmt.Fprint(out, "Continue? [y/N] ")
			line, eof := readLine(in)
			if !confirmed(line) {
				if eof {
					fmt.Fprintln(out) // end the prompt line
				}
				fmt.Fprintln(out, "Cancelled")
				return 0
			}
		}
		rctx, cancel := context.WithTimeout(ctx, cliclient.RunTimeout(plan))
		results, runWarns, r := cliclient.RestoreRun(rctx, s.caller(), id)
		cancel()
		if r.Name() != "" {
			return fail(errOut, r)
		}
		fmt.Fprint(out, resultReport(results))
		for _, w := range runWarns {
			fmt.Fprintln(errOut, "preppy: warning:", clean(w))
		}
		return 0
	})
}

// confirmed reports whether an answer to the prompt is "y" or "yes", in any
// case; surrounding white space is ignored.
func confirmed(answer string) bool {
	a := strings.ToLower(strings.TrimSpace(answer))
	return a == "y" || a == "yes"
}

func launches(plan []cliclient.PlanEntry) int {
	n := 0
	for _, e := range plan {
		if e.Action == "launch" {
			n++
		}
	}
	return n
}

// stateNames are the display names of the plan states; an unknown value is
// shown as is (docs/protocol.md §3.2).
var stateNames = map[string]string{
	"maximized":  "maximized",
	"fullscreen": "fullscreen",
	"minimized":  "minimized",
	"above":      "always on top",
}

// statusNames are the result statuses of FR-307.
var statusNames = map[string]string{
	"placed":        "placed",
	"partial":       "partially placed",
	"not_placed":    "not placed",
	"not_opened":    "not opened",
	"launch_failed": "launch failed",
	"skipped":       "skipped",
	"already_open":  "already open, skipped",
}

func name(names map[string]string, v string) string {
	if n, ok := names[v]; ok {
		return n
	}
	return clean(v)
}

func appName(id string) string {
	if id == "" {
		return "(no AppID)"
	}
	return clean(id)
}

// planReport is the plan and the pre-check report (FR-304).
func planReport(plan []cliclient.PlanEntry, warns []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Restore plan (%d window(s), %d to launch):\n", len(plan), launches(plan))
	for _, e := range plan {
		fmt.Fprintf(&b, "  %d. %s: ", e.Order, appName(e.AppID))
		switch e.Action {
		case "launch":
			fmt.Fprintf(&b, "will launch (%s)\n", clean(e.Command))
			fmt.Fprintf(&b, "       place: %s\n", placementText(e))
			for _, d := range e.Documents {
				fmt.Fprintf(&b, "       document: %s\n", clean(d))
			}
		case "skip":
			fmt.Fprintf(&b, "will be skipped: %s\n", clean(e.Reason))
		case "already_open":
			b.WriteString("already open, will be skipped\n")
		default:
			fmt.Fprintf(&b, "%s\n", clean(e.Action))
		}
	}
	if len(warns) > 0 {
		b.WriteString("Pre-check warnings:\n")
		for _, w := range warns {
			fmt.Fprintf(&b, "  - %s\n", clean(w))
		}
	}
	return b.String()
}

func placementText(e cliclient.PlanEntry) string {
	var parts []string
	if e.Monitor == "" {
		parts = append(parts, "no monitor, position will not be set")
	} else {
		r := e.Rect
		pos := fmt.Sprintf("%s, (%d, %d)", clean(e.Monitor), r[0], r[1])
		if r[2] > 0 {
			pos += fmt.Sprintf(" %d×%d", r[2], r[3])
		} else {
			pos += ", size unknown"
		}
		parts = append(parts, pos)
	}
	if e.Workspace >= 0 {
		parts = append(parts, fmt.Sprintf("workspace %d", e.Workspace+1))
	}
	for _, s := range e.State {
		parts = append(parts, name(stateNames, s))
	}
	return strings.Join(parts, ", ")
}

// resultReport is the per-window result (FR-307).
func resultReport(rs []cliclient.RunResult) string {
	var b strings.Builder
	b.WriteString("Result:\n")
	for _, r := range rs {
		fmt.Fprintf(&b, "  %d. %s: %s", r.Order, appName(r.AppID), name(statusNames, r.Status))
		if r.Detail != "" {
			fmt.Fprintf(&b, " (%s)", clean(r.Detail))
		}
		b.WriteString("\n")
	}
	return b.String()
}
