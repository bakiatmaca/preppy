// SPDX-License-Identifier: GPL-2.0-or-later
// Generated from preppy/internal/extproto/classify.go (specs/gui FR-814); do not edit.
// Regenerate: cd preppy && go test ./internal/extproto/ -run TestGUIMessages -update-gui

// Result name (docs/protocol.md §5.2) → CLI message; %s is the detail.
export const MESSAGES = Object.freeze({
    DaemonFailed: "communication with preppyd failed: %s", // exit code 1
    ExtensionMissing: "GNOME extension is not installed or is disabled (%s); install or enable the extension", // exit code 2
    ExtensionIncompatible: "Extension version is incompatible (%s); log out and log back in", // exit code 3
    CallerRejected: "GNOME extension rejected preppyd's call: daemon path %s is not in the extension's allow list", // exit code 4
    ShellRestarted: "GNOME Shell restarted; %s", // exit code 5
    ShellNotRunning: "GNOME Shell is not running (%s)", // exit code 6
    DaemonIncompatible: "Daemon and CLI versions are incompatible (%s); bring preppy and preppyd to the same version", // exit code 7
    ExtensionFailed: "GNOME extension call failed: %s", // exit code 8
    DaemonNotRunning: "preppyd is not running (%s)", // exit code 9
    ExtensionError: "GNOME extension is in an error state: %s", // exit code 10
    ExtensionOutOfDate: "Extension does not support this GNOME version; update the extension", // exit code 11
    ExtensionBusy: "GNOME extension state is changing (%s); wait and try again", // exit code 12
    RecordingActive: "A recording is already open; run ppsave stop first", // exit code 13
    NoRecording: "No open recording; run ppsave start first", // exit code 14
    NothingRecorded: "No new windows; the previous recording was kept", // exit code 15
    RecordWriteFailed: "Could not write the recording: %s; the previous recording was kept", // exit code 16
    RecordingMissing: "No recording (%s); run ppsave start, then ppsave stop", // exit code 17
    RecordingInvalid: "Could not read the recording: %s", // exit code 18
    PlanStale: "Plan is out of date (%s); run pprestore again", // exit code 19
    RestoreActive: "A restore is already running", // exit code 20
    ProfileInvalid: "Invalid profile name: %s", // exit code 21
});

// ExtensionMissing with this detail has its own message.
export const DETAIL_NOT_RUNNING = "enabled, not running";
export const NOT_RUNNING_MESSAGE = "GNOME extension is enabled but not running now (is the screen locked?); unlock the screen and try again";
