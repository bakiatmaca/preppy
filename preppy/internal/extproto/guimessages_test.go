// SPDX-License-Identifier: GPL-2.0-or-later

package extproto

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

var updateGUI = flag.Bool("update-gui", false, "rewrite ../preppy-gui/src/messages.js from the results table")

// guiMessages is the GUI's copy of the results table (specs/gui FR-814).
var guiMessages = filepath.Join("..", "..", "..", "preppy-gui", "src", "messages.js")

// renderGUIMessages renders the results table as an ES module: result name →
// message (with %s for the detail), sorted by exit code.
func renderGUIMessages(t *testing.T) []byte {
	t.Helper()
	str := func(s string) string {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		if err := e.Encode(s); err != nil {
			t.Fatal(err)
		}
		return string(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
	}
	type row struct {
		name string
		code int
		msg  string
	}
	var rows []row
	for k, r := range results {
		if k != kindSuccess {
			rows = append(rows, row{r.name, r.code, r.msg})
		}
	}
	slices.SortFunc(rows, func(a, b row) int { return a.code - b.code })

	var b bytes.Buffer
	b.WriteString("// SPDX-License-Identifier: GPL-2.0-or-later\n")
	b.WriteString("// Generated from preppy/internal/extproto/classify.go (specs/gui FR-814); do not edit.\n")
	b.WriteString("// Regenerate: cd preppy && go test ./internal/extproto/ -run TestGUIMessages -update-gui\n\n")
	b.WriteString("// Result name (docs/protocol.md §5.2) → CLI message; %s is the detail.\n")
	b.WriteString("export const MESSAGES = Object.freeze({\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "    %s: %s, // exit code %d\n", r.name, str(r.msg), r.code)
	}
	b.WriteString("});\n\n")
	b.WriteString("// ExtensionMissing with this detail has its own message.\n")
	fmt.Fprintf(&b, "export const DETAIL_NOT_RUNNING = %s;\n", str(DetailNotRunning))
	fmt.Fprintf(&b, "export const NOT_RUNNING_MESSAGE = %s;\n", str(notRunningMessage))
	return b.Bytes()
}

// specs/gui FR-814: the GUI's message table is the CLI's. Skipped where the
// GUI project is not next to this one (e.g. the source archive of preppy).
func TestGUIMessages(t *testing.T) {
	dir := filepath.Dir(filepath.Dir(guiMessages))
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("no GUI project at %s", dir)
	}
	want := renderGUIMessages(t)
	if *updateGUI {
		if err := os.WriteFile(guiMessages, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(guiMessages)
	if err != nil {
		t.Fatalf("%v (regenerate with -update-gui)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the results table; regenerate with: go test ./internal/extproto/ -run TestGUIMessages -update-gui", guiMessages)
	}
}
