// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"cmp"
	"math"
	"slices"
)

// Editing a profile (specs/profile-edit, specs/profile-reorder). Like Normalize these functions are
// pure and do not change their arguments; the daemon reads and writes.

// RemoveWindow returns r without the window order, the others renumbered from
// 1 and otherwise unchanged (FR-902). ok is false if r has no such window.
func RemoveWindow(r Recording, order int) (out Recording, ok bool) {
	out = Recording{Windows: []Window{}, Monitors: r.Monitors}
	for _, w := range r.Windows {
		if w.Order == order {
			ok = true
			continue
		}
		w.Order = len(out.Windows) + 1
		out.Windows = append(out.Windows, w)
	}
	return out, ok
}

// Reorder returns r with its windows in the launch order given by orders, the
// Order of every window of r exactly once (specs/profile-reorder FR-1005).
// Restore sorts by stable_sequence: the values of r are given to the windows
// again, ascending in the new order; equal ones keep the order of the file.
// Nothing else changes. ok is false if a window is missing, repeated or
// unknown (FR-1009).
func Reorder(r Recording, orders []int) (out Recording, ok bool) {
	if len(orders) != len(r.Windows) {
		return Recording{}, false
	}
	byOrder := make(map[int]Window, len(r.Windows))
	seqs := make([]uint32, len(r.Windows))
	for i, w := range r.Windows {
		byOrder[w.Order], seqs[i] = w, w.StableSequence
	}
	slices.Sort(seqs)
	out = Recording{Windows: make([]Window, len(orders)), Monitors: r.Monitors}
	for i, o := range orders {
		w, found := byOrder[o]
		if !found {
			return Recording{}, false
		}
		delete(byOrder, o)
		w.Order, w.StableSequence = i+1, seqs[i]
		out.Windows[i] = w
	}
	return out, true
}

// Append returns r with the windows of added after its own (FR-907). Both
// have hashed monitor serials (HashSerials).
//
//   - The windows of r do not change. stable_sequence and stacking_index mean
//     something only within one session, and restore sorts by them: the added
//     windows get values above those of r, in their own order.
//   - The focus of r stays; an added window keeps its own only if no window
//     of r has it (FR-914).
//   - A monitor of added that r does not have is taken over if an added
//     window is on it. The monitors of r do not change; a window on one whose
//     geometry is different now is converted to the stored one (FR-913).
func Append(r, added Recording) Recording {
	out := Recording{Windows: slices.Clone(r.Windows), Monitors: slices.Clone(r.Monitors)}
	var maxSeq, maxStack uint32
	focused := false
	for _, w := range r.Windows {
		maxSeq, maxStack = max(maxSeq, w.StableSequence), max(maxStack, w.StackingIndex)
		focused = focused || w.HasFocus
	}

	byStack := make([]int, len(added.Windows))
	for i := range byStack {
		byStack[i] = i
	}
	slices.SortStableFunc(byStack, func(a, b int) int {
		return cmp.Compare(added.Windows[a].StackingIndex, added.Windows[b].StackingIndex)
	})
	stack := make([]uint32, len(added.Windows))
	for rank, i := range byStack {
		stack[i] = above(maxStack, rank)
	}

	used := map[MonitorID]bool{}
	for i, w := range added.Windows {
		w.Order = len(out.Windows) + 1
		w.StableSequence, w.StackingIndex = above(maxSeq, i), stack[i]
		w.HasFocus = w.HasFocus && !focused
		if w.Monitor != nil {
			used[*w.Monitor] = true
			was, now := findMonitor(r.Monitors, *w.Monitor), findMonitor(added.Monitors, *w.Monitor)
			if was != nil && now != nil && was.Logical != nil && now.Logical != nil {
				w.FrameRect = moveRect(w.FrameRect, *now.Logical, *was.Logical)
			}
		}
		out.Windows = append(out.Windows, w)
	}
	for _, m := range added.Monitors {
		if used[m.MonitorID] && findMonitor(r.Monitors, m.MonitorID) == nil {
			out.Monitors = append(out.Monitors, m)
		}
	}
	return out
}

// above is base + 1 + i, at most the largest value: restore sorts stably, so
// equal values keep the order of the file.
func above(base uint32, i int) uint32 {
	return uint32(min(uint64(base)+1+uint64(i), math.MaxUint32))
}

func findMonitor(ms []Monitor, id MonitorID) *Monitor {
	for i := range ms {
		if ms[i].MonitorID == id {
			return &ms[i]
		}
	}
	return nil
}

// moveRect moves a rectangle from a monitor at from to the same place on a
// monitor at to, scaled by the ratio of the sizes (as restore FR-303).
func moveRect(r Rect, from, to Logical) Rect {
	return Rect{
		X:      to.X + Scale(r.X-from.X, from.Width, to.Width),
		Y:      to.Y + Scale(r.Y-from.Y, from.Height, to.Height),
		Width:  Scale(r.Width, from.Width, to.Width),
		Height: Scale(r.Height, from.Height, to.Height),
	}
}

// Scale maps v from a length of from to a length of to, rounded.
func Scale(v, from, to int32) int32 {
	if from <= 0 || from == to {
		return v
	}
	return int32(math.Round(float64(v) * float64(to) / float64(from)))
}
