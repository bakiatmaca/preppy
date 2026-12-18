// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"slices"
	"strings"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/procctx"
)

// privateApps are applications whose process context is never recorded
// (security audit F-05; specs/record FR-207a): password managers and
// authenticators. Their command line and working directory name vaults and
// key files. The window itself is recorded, so the application is still
// started on restore, without arguments. Ids are compared without the
// ".desktop" suffix, case-insensitive.
var privateApps = []string{
	"org.keepassxc.keepassxc",
	"keepassxc",
	"com.bitwarden.desktop",
	"bitwarden",
	"1password",
	"com.onepassword.onepassword",
	"org.gnome.world.secrets",
	"org.gnome.seahorse.application",
	"com.belmoussaoui.authenticator",
	"org.kde.keysmith",
	"enpass",
}

// privateArgs mark a private (incognito) browser window: the process context
// of such a process is not recorded either.
var privateArgs = []string{
	"--private-window", "-private-window", "--private", "-private",
	"--incognito", "-incognito", "--inprivate",
}

// isPrivate reports whether the process context of w (process p) must not
// be recorded. wm_class is compared too: a window from a toolbox container
// often has no application id of its own ("window:N"), and a Qt application
// such as KeePassXC has no gtk_application_id (security audit P-08).
func isPrivate(w extproto.Window, p procctx.Process) bool {
	for _, id := range []func() (string, bool){w.AppID, w.SandboxedAppID, w.GtkApplicationID, w.WMClass} {
		if s, ok := id(); ok {
			s = strings.ToLower(strings.TrimSuffix(s, ".desktop"))
			if slices.Contains(privateApps, s) {
				return true
			}
		}
	}
	for _, a := range p.Argv {
		name, _, _ := strings.Cut(a, "=")
		if slices.Contains(privateArgs, strings.ToLower(name)) {
			return true
		}
	}
	return false
}
