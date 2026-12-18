// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"testing"

	"github.com/bakiatmaca/preppy/preppy/internal/procctx"
)

// Security audit P-08: a password manager in a toolbox container has no
// application id of its own ("window:N"); its wm_class marks it private
// (FR-207a). The window, its container and wm_class are still recorded.
func TestNormalizePrivateByWMClass(t *testing.T) {
	end := windows(t, []map[string]any{
		{"id": "1", "stable_sequence": float64(1), "pid": float64(10), "app_id": "window:4", "wm_class": "KeePassXC"},
		{"id": "2", "stable_sequence": float64(2), "pid": float64(20), "app_id": "window:5", "wm_class": "Code"},
	})
	procs := map[uint32]procctx.Process{
		10: {PID: 10, Argv: []string{"keepassxc", "/home/u/vault.kdbx"}, Cwd: "/home/u", Container: "dev"},
		20: {PID: 20, Argv: []string{"/usr/share/code/code", "/home/u/proj"}, Container: "dev"},
	}
	r := Normalize(nil, end, procs, nil)
	if len(r.Windows) != 2 {
		t.Fatalf("windows = %d", len(r.Windows))
	}
	k := r.Windows[0]
	if k.Process != nil {
		t.Errorf("private process recorded: %+v", k.Process)
	}
	if k.Container == nil || *k.Container != "dev" || k.WMClass == nil || *k.WMClass != "KeePassXC" {
		t.Errorf("container/wm_class not recorded: %v %v", k.Container, k.WMClass)
	}
	if r.Windows[1].Process == nil {
		t.Error("ordinary toolbox process not recorded")
	}
}
