// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// clean makes a string from the daemon safe to print on a terminal
// (security audit V-03). File names, URIs, .desktop Exec values and D-Bus
// error bodies may hold ESC, CR, newlines or bidi overrides; printed as is
// they could rewrite or hide lines of the plan shown before "Continue?".
// Control characters, bidi formatting characters and invalid UTF-8 are
// written as \xNN or \uNNNN; everything else is kept.
func clean(s string) string {
	if !needsClean(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n <= 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case unsafeRune(r) && r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		case unsafeRune(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

func needsClean(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if unsafeRune(r) {
			return true
		}
	}
	return false
}

// unsafeRune: C0 and C1 controls, DEL, and the bidi formatting characters
// that reorder text on screen (LRM, RLM, LRE…RLO, LRI…PDI).
func unsafeRune(r rune) bool {
	return unicode.IsControl(r) ||
		r == 0x200e || r == 0x200f ||
		(r >= 0x202a && r <= 0x202e) ||
		(r >= 0x2066 && r <= 0x2069)
}
