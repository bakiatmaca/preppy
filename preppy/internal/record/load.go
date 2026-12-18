// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Loaded is a recording file read back (restore FR-301).
type Loaded struct {
	// SchemaVersion is 4 (toolbox-apps FR-702: older files are refused).
	// Monitor serials are keyed hashes (HashSerial): compare them with
	// HashMonitors of the current monitors.
	SchemaVersion int
	RecordedAt    time.Time
	Recording
	// Digest is the SHA-256 of the file bytes: a plan made from them is
	// stale once the file has another digest (FR-304, PlanStale).
	Digest [sha256.Size]byte
}

// Supported schema versions, oldest first: only the current one
// (toolbox-apps FR-702, no backward compatibility).
const minSchemaVersion = SchemaVersion

// Load parses recording file bytes written by Encode. The error text is the
// detail of RecordingInvalid (in Turkish, shown as is): bad JSON, a missing or
// unsupported schema_version, a missing windows list or a bad recorded_at.
// Unknown keys are ignored.
func Load(data []byte) (Loaded, error) {
	var head struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return Loaded{}, fmt.Errorf("malformed JSON: %v", err)
	}
	if head.SchemaVersion == nil {
		return Loaded{}, errors.New("missing schema_version")
	}
	v := *head.SchemaVersion
	if v < minSchemaVersion || v > SchemaVersion {
		return Loaded{}, fmt.Errorf("schema_version %d not supported (supported: %d)", v, SchemaVersion)
	}
	var f file
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&f); err != nil {
		return Loaded{}, fmt.Errorf("malformed JSON: %v", err)
	}
	if f.Windows == nil {
		return Loaded{}, errors.New("missing windows list")
	}
	at, err := time.Parse(time.RFC3339, f.RecordedAt)
	if err != nil {
		return Loaded{}, fmt.Errorf("invalid recorded_at: %q", f.RecordedAt)
	}
	for i, w := range f.Windows {
		if w.Order != i+1 {
			return Loaded{}, fmt.Errorf("window %d: order %d, should be %d", i+1, w.Order, i+1)
		}
	}
	return Loaded{
		SchemaVersion: v,
		RecordedAt:    at,
		Recording:     Recording{Windows: f.Windows, Monitors: f.Monitors},
		Digest:        sha256.Sum256(data),
	}, nil
}
