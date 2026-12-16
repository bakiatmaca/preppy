// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// SerialHashPrefix starts a hashed monitor serial (schema 3).
const SerialHashPrefix = "h1:"

// HashSerial returns the serial as written to the recording from schema 3
// on (security audit F-07): "h1:" and the first 16 hex digits of
// HMAC-SHA256(key, serial). key is the machine id (/etc/machine-id), so the
// same monitor gives the same value on this machine, and the EDID serial, a
// hardware identifier, is not in the file. An empty serial stays empty; a
// value that is already hashed is kept.
func HashSerial(serial string, key []byte) string {
	if serial == "" || strings.HasPrefix(serial, SerialHashPrefix) {
		return serial
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte(serial))
	return SerialHashPrefix + hex.EncodeToString(m.Sum(nil))[:16]
}

// HashSerials hashes every monitor serial of r in place: the topology and
// each window's monitor.
func HashSerials(r *Recording, key []byte) {
	for i := range r.Monitors {
		r.Monitors[i].Serial = HashSerial(r.Monitors[i].Serial, key)
	}
	for i := range r.Windows {
		if m := r.Windows[i].Monitor; m != nil {
			h := *m
			h.Serial = HashSerial(h.Serial, key)
			r.Windows[i].Monitor = &h
		}
	}
}

// HashMonitors returns a copy of ms with hashed serials, to compare the
// monitors now with a recording of schema 3 or later.
func HashMonitors(ms []Monitor, key []byte) []Monitor {
	if ms == nil {
		return nil
	}
	out := make([]Monitor, len(ms))
	copy(out, ms)
	for i := range out {
		out[i].Serial = HashSerial(out[i].Serial, key)
	}
	return out
}
