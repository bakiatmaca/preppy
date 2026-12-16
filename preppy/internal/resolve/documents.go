// SPDX-License-Identifier: GPL-2.0-or-later

package resolve

import (
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/redact"
)

// noteArgvMismatch is the plan note of a window whose recorded argv was not
// started from its .desktop Exec (open-documents FR-501 a).
const noteArgvMismatch = "argv does not match Exec; will open without documents"

var (
	// uriRE is a "scheme://" argument (RFC 3986 scheme).
	uriRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)
	// portalRE is a Flatpak document portal path: not a document
	// (open-documents Out of scope).
	portalRE = regexp.MustCompile(`^/run/user/[0-9]+/doc(/|$)`)
)

// documents finds the documents of a recorded process from its argv and
// cwd (open-documents FR-501):
//
//	a. the base name of the Exec program word is that of argv[0] or, for an
//	   interpreter start (python3 /usr/bin/x), of argv[1]; else there are no
//	   documents and note says so;
//	b. from the arguments after the matching one, the fixed Exec words
//	   (words with no field code) are taken out in order;
//	c. arguments starting with "-" are dropped, except after "--" (which is
//	   dropped too);
//	d. masked arguments (redact.Mask) and document portal paths are dropped;
//	e. what is left is a document if it is a "scheme://" URI, an absolute
//	   path, or a path relative to cwd that exists in root now; other
//	   relative arguments are dropped silently.
//
// Documents are absolute paths or URIs, in argv order. An empty argv gives
// no documents and no note (FR-505).
func documents(exec string, argv []string, cwd string, root fs.FS) (docs []string, note string) {
	if len(argv) == 0 {
		return nil, ""
	}
	words, err := splitExec(exec)
	if err != nil || len(words) == 0 {
		return nil, noteArgvMismatch
	}
	prog := path.Base(words[0].s)
	var rest []string
	switch {
	case path.Base(argv[0]) == prog:
		rest = argv[1:]
	case len(argv) > 1 && path.Base(argv[1]) == prog:
		rest = argv[2:]
	default:
		return nil, noteArgvMismatch
	}

	rest = withoutFixed(rest, words[1:])

	afterDashes := false
	for _, a := range rest {
		switch {
		case !afterDashes && a == "--":
			afterDashes = true
			continue
		case !afterDashes && strings.HasPrefix(a, "-"):
			continue
		case a == "" || strings.Contains(a, redact.Mask) || portalRE.MatchString(a):
			continue
		}
		switch {
		case uriRE.MatchString(a):
			docs = append(docs, a)
		case path.IsAbs(a):
			docs = append(docs, path.Clean(a))
		case cwd != "" && path.IsAbs(cwd):
			p := path.Join(cwd, a)
			if _, err := fs.Stat(root, rel(p)); err == nil {
				docs = append(docs, p)
			}
		}
	}
	return docs, ""
}

// withoutFixed takes the fixed Exec words out of args in order: each one
// removes its first occurrence after the previous removed argument. A word
// with a field code is not fixed; "%%" is a literal "%".
func withoutFixed(args []string, words []word) []string {
	var fixed []string
	for _, w := range words {
		if s, ok := fixedWord(w); ok {
			fixed = append(fixed, s)
		}
	}
	out := make([]string, 0, len(args))
	i := 0
	for _, a := range args {
		if i < len(fixed) && a == fixed[i] {
			i++
			continue
		}
		out = append(out, a)
	}
	return out
}

func fixedWord(w word) (string, bool) {
	if !strings.Contains(strings.ReplaceAll(w.s, "%%", ""), "%") {
		return strings.ReplaceAll(w.s, "%%", "%"), true
	}
	return "", false
}

// withDocuments gives l (MethodExec or MethodDBus, from .desktop e) the
// documents of the recorded window w (open-documents FR-501…FR-503):
//
//   - a local document that is not in env.Root now is dropped with a
//     warning (FR-503);
//   - MethodDBus: all documents as URIs in URIs, for
//     org.freedesktop.Application.Open;
//   - MethodExec: the first standalone %F/%U gets all documents, %f/%u the
//     first one (the rest: warning; user decision 2026-12-15); %f/%F take
//     local paths (a non-local URI is dropped with a warning), %u/%U URIs;
//     no file field code: no documents and a warning.
//
// Documents are shown in the plan: local files as paths, other URIs as
// they are (FR-504); Command shows the form given to the application. Notes go to Warnings. A window without a recorded argv is
// unchanged (FR-505).
// warnRemote marks a document that is not a local file in the plan's
// warnings (security audit V-04): a recording that was changed or shared
// can make an application connect to any server.
func warnRemote(l *Launch, d string) {
	if _, local := localPath(d); !local {
		l.Warnings = append(l.Warnings, "network document, the application will connect to it: "+d)
	}
}

func withDocuments(l Launch, e entry, w record.Window, env Env) Launch {
	if w.Process == nil || len(w.Process.Argv) == 0 {
		return l
	}
	cwd := ""
	if w.Process.Cwd != nil {
		cwd = *w.Process.Cwd
	}
	docs, note := documents(e.str("Exec"), w.Process.Argv, cwd, env.Root)
	if note != "" {
		l.Warnings = append(l.Warnings, note)
	}
	var kept []string
	for _, d := range docs {
		if p, local := localPath(d); local {
			if _, err := fs.Stat(env.Root, rel(p)); err != nil {
				l.Warnings = append(l.Warnings, "document missing: "+d+"; will open without it")
				continue
			}
		}
		kept = append(kept, d)
	}
	if len(kept) == 0 {
		return l
	}

	if l.Method == MethodDBus {
		for _, d := range kept {
			warnRemote(&l, d)
			l.URIs = append(l.URIs, toURI(d))
			l.Documents = append(l.Documents, readable(d))
		}
		l.Command = "D-Bus Open: " + l.BusName + " " + strings.Join(redact.Argv(l.URIs), " ")
		return l
	}

	code := fileFieldCode(e.str("Exec"))
	if code == "" {
		l.Warnings = append(l.Warnings, "application takes no documents (no %f %F %u %U in Exec); will open without documents: "+strings.Join(kept, ", "))
		return l
	}
	var args []string
	for _, d := range kept {
		if code == "%u" || code == "%U" {
			warnRemote(&l, d)
			args = append(args, toURI(d))
			continue
		}
		p, local := localPath(d)
		if !local {
			l.Warnings = append(l.Warnings, "non-local URI will not be passed (Exec "+code+" takes local files): "+d)
			continue
		}
		args = append(args, p)
	}
	if (code == "%f" || code == "%u") && len(args) > 1 {
		l.Warnings = append(l.Warnings, "application takes a single document (Exec "+code+"); not passed: "+strings.Join(args[1:], ", "))
		args = args[:1]
	}
	if len(args) == 0 {
		return l
	}
	argv, err := execArgvWith(e.str("Exec"), e, args)
	if err != nil {
		return l
	}
	l.Argv = argv
	for _, a := range args {
		l.Documents = append(l.Documents, readable(a))
	}
	l.Command = strings.Join(redact.Argv(argv), " ")
	return l
}

// localPath is the local file of a document: an absolute path, or the path
// of a file:// URI with no host (or localhost). local is false for other
// URIs.
func localPath(d string) (p string, local bool) {
	if path.IsAbs(d) {
		return d, true
	}
	u, err := url.Parse(d)
	if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") || !path.IsAbs(u.Path) {
		return "", false
	}
	return path.Clean(u.Path), true
}

// readable is a document as the plan shows it: a local file as its path.
func readable(d string) string {
	if p, local := localPath(d); local {
		return p
	}
	return d
}

// toURI is a document as a URI: a path becomes a file:// URI (percent
// encoded), a URI is kept as is.
func toURI(d string) string {
	if !path.IsAbs(d) {
		return d
	}
	return (&url.URL{Scheme: "file", Path: d}).String()
}
