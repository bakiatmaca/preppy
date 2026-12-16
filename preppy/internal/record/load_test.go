// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"bytes"
	"crypto/sha256"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Every golden recording loads, and Encode of what was loaded gives the same
// bytes (T-304): Load reads everything Encode writes.
func TestLoadGoldenRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	files, _ := filepath.Glob("testdata/*.input.json")
	if len(files) == 0 {
		t.Fatal("no golden inputs")
	}
	for _, in := range files {
		begin, end, procs, mons := loadInput(t, in)
		data := Encode(Normalize(begin, end, procs, mons), at)
		l, err := Load(data)
		if err != nil {
			t.Fatalf("%s: Load: %v", in, err)
		}
		if l.SchemaVersion != SchemaVersion || !l.RecordedAt.Equal(at) || l.Digest != sha256.Sum256(data) {
			t.Errorf("%s: header = %d %v %x", in, l.SchemaVersion, l.RecordedAt, l.Digest[:4])
		}
		if again := Encode(l.Recording, l.RecordedAt); !bytes.Equal(again, data) {
			t.Errorf("%s: Encode(Load(x)) != x\n%s\n---\n%s", in, again, data)
		}
	}
}

// A schema 1 file (no logical geometry) loads; its monitors have no Logical
// even if the file carries one.
func TestLoadSchema1(t *testing.T) {
	data := []byte(`{"schema_version": 1, "recorded_at": "2026-12-14T18:00:00Z",
		"windows": [{"order": 1, "stable_sequence": 3, "app_id": "org.gnome.TextEditor.desktop",
		             "frame_rect": {"x": 1, "y": 2, "width": 3, "height": 4},
		             "monitor": {"connector": "Virtual-1", "vendor": "", "product": "", "serial": ""}}],
		"monitors": [{"connector": "Virtual-1", "vendor": "RHT", "product": "Q", "serial": "",
		              "logical": {"x": 9, "y": 9, "width": 9, "height": 9, "scale": 1, "transform": 0, "primary": true}}]}`)
	l, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	w := l.Windows[0]
	if l.SchemaVersion != 1 || *w.AppID != "org.gnome.TextEditor.desktop" || w.FrameRect.Width != 3 || w.Monitor.Connector != "Virtual-1" {
		t.Errorf("loaded = %+v", l)
	}
	if len(l.Monitors) != 1 || l.Monitors[0].Connector != "Virtual-1" || l.Monitors[0].Logical != nil {
		t.Errorf("monitors = %+v", l.Monitors)
	}
}

// AC-301 (unit): bad files are refused with a reason (RecordingInvalid
// detail); nothing panics.
func TestLoadInvalid(t *testing.T) {
	cases := map[string]struct{ data, want string }{
		"empty":           {"", "malformed JSON"},
		"not json":        {"{", "malformed JSON"},
		"no version":      {`{"windows": []}`, "missing schema_version"},
		"version 0":       {`{"schema_version": 0, "windows": []}`, "schema_version 0 not supported"},
		"future version":  {`{"schema_version": 9, "windows": []}`, "schema_version 9 not supported"},
		"version string":  {`{"schema_version": "2", "windows": []}`, "malformed JSON"},
		"no windows":      {`{"schema_version": 2, "recorded_at": "2026-12-14T18:00:00Z"}`, "missing windows list"},
		"bad recorded_at": {`{"schema_version": 2, "recorded_at": "yesterday", "windows": []}`, "invalid recorded_at"},
		"wrong type":      {`{"schema_version": 2, "recorded_at": "2026-12-14T18:00:00Z", "windows": [{"order": "1"}]}`, "malformed JSON"},
		"order gap":       {`{"schema_version": 2, "recorded_at": "2026-12-14T18:00:00Z", "windows": [{"order": 2}]}`, "order 2, should be 1"},
		"array":           {`[]`, "malformed JSON"},
	}
	for name, c := range cases {
		_, err := Load([]byte(c.data))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want ...%q", name, err, c.want)
		}
	}
}

// Unknown keys (a later minor addition) are ignored.
func TestLoadUnknownKeys(t *testing.T) {
	data := []byte("{\"schema_version\": 2, \"recorded_at\": \"2026-12-14T18:00:00Z\", \"future\": 1, \"windows\": [], \"monitors\": null}\n")
	if _, err := Load(data); err != nil {
		t.Errorf("Load = %v", err)
	}
}
