// SPDX-License-Identifier: GPL-2.0-or-later
//go:build devtools

// --check-extension runs internal/daemon's Begin check once against the real
// extension (specs/protocol T-040). It exists only in binaries built with
// -tags devtools: a development and test tool, not part of the D-Bus
// contract, the CLI or the shipped daemon.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/daemon"
	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
)

func init() {
	devFlags["--check-extension"] = checkExtensionMain
}

// checkExtensionMain connects to the session bus and runs checkExtension.
// A bus connection failure exits with 1.
func checkExtensionMain() int {
	conn, err := bus.ConnectSession()
	if err != nil {
		fmt.Fprintln(os.Stderr, "preppyd:", err)
		return 1
	}
	defer conn.Close()
	selfExe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		selfExe = "?"
	}
	return checkExtension(os.Stdout, shellclient.New(conn), selfExe)
}

// checkExtension runs Begin once, writes the result name, the message, the
// number of window records and the shell identity (pid starttime; 0 0 when
// the check failed) to w, and returns the result's exit code.
func checkExtension(w io.Writer, shell daemon.Shell, selfExe string) int {
	snap, r := daemon.New(shell, selfExe).Begin()
	name := r.Name()
	if name == "" {
		name = "Success"
	}
	fmt.Fprintf(w, "result: %s\nmessage: %s\nwindows: %d\nshell: %d %d\n",
		name, r.Message(), len(snap.Windows), snap.Shell.PID, snap.Shell.StartTime)
	return r.ExitCode()
}
