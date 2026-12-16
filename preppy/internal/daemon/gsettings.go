// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// WorkspacesOnlyOnPrimary reads org.gnome.mutter workspaces-only-on-primary
// with gsettings, in env (os.Environ). GNOME Shell sets the key only for the
// GNOME desktop ([org.gnome.mutter:GNOME] in 00_org.gnome.shell.gschema.override;
// mutter's own default is false), so XDG_CURRENT_DESKTOP is GNOME when env
// does not set it: preppy runs only in a GNOME session.
func WorkspacesOnlyOnPrimary(env []string) func(context.Context) (bool, error) {
	env = gnomeDesktopEnv(env)
	return func(ctx context.Context) (bool, error) {
		cmd := exec.CommandContext(ctx, "gsettings", "get", "org.gnome.mutter", "workspaces-only-on-primary")
		cmd.Env = env
		out, err := cmd.Output()
		if err != nil {
			return false, fmt.Errorf("gsettings: %w", err)
		}
		return parseGSettingsBool(string(out))
	}
}

// gnomeDesktopEnv is env with XDG_CURRENT_DESKTOP=GNOME if it is unset or
// empty.
func gnomeDesktopEnv(env []string) []string {
	out := make([]string, 0, len(env)+1)
	set := false
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "XDG_CURRENT_DESKTOP="); ok {
			if v == "" {
				continue
			}
			set = true
		}
		out = append(out, kv)
	}
	if !set {
		out = append(out, "XDG_CURRENT_DESKTOP=GNOME")
	}
	return out
}

// parseGSettingsBool parses gsettings get output of a boolean key.
func parseGSettingsBool(s string) (bool, error) {
	switch strings.TrimSpace(s) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("gsettings: unexpected value %q", strings.TrimSpace(s))
}
