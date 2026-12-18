// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"strings"
	"testing"

	"github.com/bakiatmaca/preppy/preppy/internal/cliclient"
)

func TestClean(t *testing.T) {
	cases := map[string]string{
		"plain /home/u/ä.txt":   "plain /home/u/ä.txt",
		"a\x1b[2Kb":             `a\x1b[2Kb`,
		"line\r\nnext":          `line\x0d\x0anext`,
		"tab\there":             `tab\x09here`,
		"c1\u009bx":             `c1\x9bx`,
		"rlo\u202etxt.exe":      `rlo\u202etxt.exe`,
		"bad\xffutf8":           `bad\xffutf8`,
		"ls\u2028fake line":     `ls\u2028fake line`,
		"ps\u2029x":             `ps\u2029x`,
		"alm\u061cx":            `alm\u061cx`,
		"zw\u200b\u2060\ufeffx": `zw\u200b\u2060\ufeffx`,
		"shy\u00ad\u180ex":      `shy\xad\u180ex`,
		"emoji 👩\u200d💻":        "emoji 👩\u200d💻",
		"":                      "",
	}
	for in, want := range cases {
		if got := clean(in); got != want {
			t.Errorf("clean(%q) = %q; want %q", in, got, want)
		}
	}
}

// Security audit V-03: a document name cannot add or rewrite plan lines.
func TestPlanReportEscapes(t *testing.T) {
	plan := []cliclient.PlanEntry{{
		Order: 1, AppID: "a.desktop", Action: "launch", Command: "a\x1b]0;title\x07",
		Documents: []string{"/tmp/r\r\x1b[2K  2. b.desktop: will launch (b)"},
	}}
	out := planReport(plan, []string{"w\nfake line"})
	if strings.ContainsAny(out, "\x1b\r\x07") || strings.Count(out, "\n") != 6 {
		t.Errorf("planReport not escaped:\n%q", out)
	}
}
