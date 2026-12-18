// SPDX-License-Identifier: GPL-2.0-or-later

package resolve

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/redact"
)

// shortcut is a host .desktop file whose Exec runs a program in a toolbox
// container (specs/toolbox-apps FR-704): its container and program.
type shortcut struct {
	e                  entry
	container, program string
}

// toolboxValueOptions are the `toolbox run` options that take a value
// (toolbox 0.x, `toolbox run --help` on Fedora 45). Any other option makes
// the Exec not a candidate (tasks.md K-T4).
var toolboxValueOptions = map[string]bool{
	"-c": true, "--container": true,
	"-d": true, "--distro": true,
	"-r": true, "--release": true,
	"--preserve-fds": true,
}

// toolboxRun parses the argv of an Exec as `toolbox run [options] [--]
// program …`: the container of --container/-c and the program. ok is false
// if argv is not such a command, has an unknown option or names no container
// (the default container is out of scope).
func toolboxRun(argv []string) (container, program string, ok bool) {
	if len(argv) < 3 || path.Base(argv[0]) != "toolbox" || argv[1] != "run" {
		return "", "", false
	}
	for i := 2; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "--":
			if i+1 < len(argv) {
				program = argv[i+1]
			}
			return container, program, container != "" && program != ""
		case !strings.HasPrefix(a, "-") || a == "-":
			return container, a, container != ""
		}
		name, value, inline := strings.Cut(a, "=")
		if !toolboxValueOptions[name] || (inline && !strings.HasPrefix(name, "--")) {
			return "", "", false
		}
		if !inline {
			if i+1 >= len(argv) {
				return "", "", false
			}
			i++
			value = argv[i]
		}
		if name == "-c" || name == "--container" {
			container = value
		}
	}
	return "", "", false
}

// unusable is why Resolve does not use the .desktop file e (FR-302 step 2);
// "" if it can be used.
func unusable(e entry, env Env) string {
	switch {
	case e.bool("Hidden"):
		return ".desktop is hidden (Hidden=true)"
	case e.str("Type") != "Application":
		return ".desktop Type is not Application: " + e.str("Type")
	case !shownIn(e, env.Getenv("XDG_CURRENT_DESKTOP")):
		return "not shown on this desktop (OnlyShowIn/NotShowIn)"
	case e.str("TryExec") != "" && !env.LookPath(e.str("TryExec")):
		return "TryExec not found: " + e.str("TryExec")
	}
	return ""
}

// toolboxShortcuts lists the candidates for container (FR-704, K-T5): the
// usable .desktop files of the data directories whose Exec is `toolbox run`
// with that container. For an id in several directories only the first
// directory's file counts. The order is the data directory order, then the
// file id in byte order. Unreadable or malformed files are no candidates.
//
// With a cache (ResolveAll) the data directories are scanned once for all
// containers (security audit V-08).
func toolboxShortcuts(env Env, container string) []shortcut {
	if env.cache == nil {
		return allToolboxShortcuts(env)[container]
	}
	if env.cache.shortcuts == nil {
		env.cache.shortcuts = allToolboxShortcuts(env)
	}
	return env.cache.shortcuts[container]
}

// allToolboxShortcuts is toolboxShortcuts for every container at once.
func allToolboxShortcuts(env Env) map[string][]shortcut {
	out := map[string][]shortcut{}
	seen := map[string]bool{}
	for _, d := range dataDirs(env.Getenv) {
		apps := path.Join(d, "applications")
		var found []shortcut
		fs.WalkDir(env.Root, rel(apps), func(p string, de fs.DirEntry, err error) error {
			if err != nil || de.IsDir() || !strings.HasSuffix(p, ".desktop") {
				return nil
			}
			id := strings.ReplaceAll(strings.TrimPrefix(p, rel(apps)+"/"), "/", "-")
			if seen[id] || !validDesktopID(id) {
				return nil
			}
			seen[id] = true
			data, err := fs.ReadFile(env.Root, p)
			if err != nil {
				return nil
			}
			keys, err := parseDesktop(string(data))
			if err != nil {
				return nil
			}
			e := entry{ID: id, File: "/" + p, keys: keys}
			if unusable(e, env) != "" {
				return nil
			}
			argv, err := execArgv(e.str("Exec"), e)
			if err != nil {
				return nil
			}
			if c, prog, ok := toolboxRun(argv); ok {
				found = append(found, shortcut{e: e, container: c, program: prog})
			}
			return nil
		})
		slices.SortFunc(found, func(a, b shortcut) int { return strings.Compare(a.e.ID, b.e.ID) })
		for _, s := range found {
			out[s.container] = append(out[s.container], s)
		}
	}
	return out
}

// containerExists is env.ContainerExists, asked once per container name with
// a cache (V-08).
func containerExists(env Env, name string) (bool, error) {
	if env.cache == nil {
		return env.ContainerExists(name)
	}
	if r, ok := env.cache.exists[name]; ok {
		return r.ok, r.err
	}
	ok, err := env.ContainerExists(name)
	env.cache.exists[name] = existsResult{ok, err}
	return ok, err
}

// selectShortcut picks the shortcut of a window among the candidates of its
// container (FR-704): those whose program has the base name of the recorded
// argv[0]; else those whose StartupWMClass is the recorded wm_class; else
// the only candidate. The first of the chosen step is used, the others are
// returned for the plan warning. ok is false if no step chooses one.
func selectShortcut(cands []shortcut, argv0, wmClass string) (chosen shortcut, others []shortcut, ok bool) {
	steps := []func(shortcut) bool{
		func(s shortcut) bool { return argv0 != "" && path.Base(s.program) == path.Base(argv0) },
		func(s shortcut) bool { return wmClass != "" && s.e.str("StartupWMClass") == wmClass },
	}
	for _, match := range steps {
		var m []shortcut
		for _, s := range cands {
			if match(s) {
				m = append(m, s)
			}
		}
		if len(m) > 0 {
			return m[0], m[1:], true
		}
	}
	if len(cands) == 1 {
		return cands[0], nil, true
	}
	return shortcut{}, nil, false
}

// validContainerName reports whether name can be a podman container name
// ([a-zA-Z0-9][a-zA-Z0-9_.-]*). The recording is not trusted: the name is
// given to podman as an argument, and must not be read as an option.
func validContainerName(name string) bool {
	if name == "" || len(name) > 253 {
		return false
	}
	for i, r := range name {
		alnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alnum && (i == 0 || (r != '_' && r != '.' && r != '-')) {
			return false
		}
	}
	return true
}

// resolveToolbox is Resolve for a window whose process ran in a toolbox
// container (FR-703…FR-706): the application is started with the Exec of
// the user's host shortcut for that container, without documents; nothing
// of the recorded argv is added (FR-705).
func resolveToolbox(w record.Window, env Env) Launch {
	container := *w.Container
	if !validContainerName(container) {
		return Launch{Reason: fmt.Sprintf("invalid container name %q", container)}
	}
	l := Launch{Container: container}
	if env.ContainerExists != nil {
		exists, err := containerExists(env, container)
		switch {
		case err != nil:
			l.Warnings = append(l.Warnings, "could not check toolbox container "+container+": "+err.Error())
		case !exists:
			l.Reason = "toolbox container does not exist: " + container
			return l
		}
	}
	argv0, wmClass := "", ""
	if w.Process != nil && len(w.Process.Argv) > 0 {
		argv0 = w.Process.Argv[0]
	}
	if w.WMClass != nil {
		wmClass = *w.WMClass
	}
	s, others, ok := selectShortcut(toolboxShortcuts(env, container), argv0, wmClass)
	if !ok {
		l.Reason = fmt.Sprintf("no .desktop shortcut with `toolbox run --container %s` for program %q (wm_class %q)", container, argv0, wmClass)
		return l
	}
	if len(others) > 0 {
		ids := make([]string, len(others))
		for i, o := range others {
			ids[i] = o.e.ID
		}
		l.Warnings = append(l.Warnings, fmt.Sprintf("several .desktop shortcuts match toolbox container %s: using %s, not %s", container, s.e.ID, strings.Join(ids, ", ")))
	}
	e := s.e
	l.DesktopID, l.DesktopFile = e.ID, e.File
	argv, err := execArgv(e.str("Exec"), e)
	if err != nil {
		l.Reason = "invalid .desktop Exec: " + err.Error()
		return l
	}
	newWindow(&l, e)
	l.Method = MethodExec
	l.Argv = argv
	l.Dir = env.Getenv("HOME")
	if p := e.str("Path"); path.IsAbs(p) {
		l.Dir = p
	}
	l.Command = strings.Join(redact.Argv(argv), " ")
	return l
}
