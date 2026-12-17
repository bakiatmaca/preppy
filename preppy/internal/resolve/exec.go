// SPDX-License-Identifier: GPL-2.0-or-later

package resolve

import (
	"errors"
	"strings"
)

// execArgv splits an Exec value (already value-unescaped) into argv and
// expands its field codes with no files or URIs (Desktop Entry Specification
// "The Exec key"): %f %F %u %U and the deprecated %d %D %n %N %v %m expand to
// nothing; %i to "--icon <Icon>" (nothing without Icon); %c to Name; %k to
// the desktop file path; %% to %. Quoting is that of splitExec.
func execArgv(exec string, e entry) ([]string, error) {
	return execArgvWith(exec, e, nil)
}

// execArgvWith is execArgv with files or URIs for the first standalone
// %f %F %u %U word (open-documents FR-502): args are already in the form
// that field code takes (fieldArgs). Other file field codes expand to
// nothing.
func execArgvWith(exec string, e entry, args []string) ([]string, error) {
	words, err := splitExec(exec)
	if err != nil {
		return nil, err
	}
	var out []string
	filled := false
	for _, w := range words {
		if !w.quoted {
			switch w.s {
			case "%f", "%F", "%u", "%U":
				if !filled {
					out = append(out, args...)
					filled = true
				}
				continue
			case "%d", "%D", "%n", "%N", "%v", "%m":
				continue
			case "%i":
				if icon := e.str("Icon"); icon != "" {
					out = append(out, "--icon", icon)
				}
				continue
			}
		}
		s, err := expand(w.s, e)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil, errors.New("Exec is empty")
	}
	return out, nil
}

// word is one argument of an Exec value, quotes removed. quoted is set if any
// part of it was quoted.
type word struct {
	s      string
	quoted bool
}

// splitExec splits an Exec value into words as GLib does
// (g_shell_parse_argv), which accepts more than the Desktop Entry
// Specification: Epiphany writes --profile='/…' for its web apps.
//
//   - '…' is literal, with no escapes;
//   - in "…", \" \` \$ \\ are escapes;
//   - outside quotes, a backslash makes the next character literal;
//   - quoted and unquoted parts with no space between them are one word.
func splitExec(s string) ([]word, error) {
	var (
		out    []word
		cur    strings.Builder
		inWord bool
		quoted bool
	)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\'', '"':
			for i++; i < len(s) && s[i] != c; i++ {
				if c == '"' && s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\"`$\\", s[i+1]) >= 0 {
					i++
				}
				cur.WriteByte(s[i])
			}
			if i >= len(s) {
				return nil, errors.New("Exec: unclosed quote")
			}
			inWord, quoted = true, true
		case '\\':
			i++
			if i >= len(s) {
				return nil, errors.New("Exec: lone \\ at the end")
			}
			cur.WriteByte(s[i])
			inWord = true
		case ' ', '\t', '\n':
			if inWord {
				out = append(out, word{cur.String(), quoted})
				cur.Reset()
				inWord, quoted = false, false
			}
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	if inWord {
		out = append(out, word{cur.String(), quoted})
	}
	return out, nil
}

// expand replaces the field codes inside one argument.
func expand(s string, e entry) (string, error) {
	if !strings.Contains(s, "%") {
		return s, nil
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		if i+1 == len(s) {
			return "", errors.New("Exec: lone % at the end")
		}
		i++
		switch s[i] {
		case '%':
			b.WriteByte('%')
		case 'c':
			b.WriteString(e.str("Name"))
		case 'k':
			b.WriteString(e.File)
		case 'f', 'F', 'u', 'U', 'd', 'D', 'n', 'N', 'v', 'm', 'i':
			// No file, URI or icon inside an argument.
		default:
			return "", errors.New("Exec: unknown field code %" + string(s[i]))
		}
	}
	return b.String(), nil
}

// fileFieldCode is the first standalone %f %F %u %U word of exec, "" if
// none (or exec is invalid).
func fileFieldCode(exec string) string {
	words, err := splitExec(exec)
	if err != nil {
		return ""
	}
	for _, w := range words {
		if !w.quoted {
			switch w.s {
			case "%f", "%F", "%u", "%U":
				return w.s
			}
		}
	}
	return ""
}
