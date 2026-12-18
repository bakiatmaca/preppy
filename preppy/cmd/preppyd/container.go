// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// containerCheckTimeout bounds one `podman container exists` (tasks.md K-T2).
const containerCheckTimeout = 5 * time.Second

// containerExists reports whether the toolbox container name exists, running
// or stopped (specs/toolbox-apps FR-706b): `podman container exists -- name`
// exits 0 if it does and 1 if it does not. Anything else (podman missing, a
// timeout, another exit code) is an error: the window is then not skipped
// (K-T2). resolve checks name before calling (validContainerName).
func containerExists(name string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), containerCheckTimeout)
	defer cancel()
	err := exec.CommandContext(ctx, "podman", "container", "exists", "--", name).Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case ctx.Err() != nil:
		return false, fmt.Errorf("podman did not answer within %s", containerCheckTimeout)
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return false, nil
	}
	return false, fmt.Errorf("podman container exists: %w", err)
}
