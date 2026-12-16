// SPDX-License-Identifier: GPL-2.0-or-later

// Package version holds the build version shared by preppy and preppyd.
package version

// Version is overridden at build time:
//
//	go build -ldflags "-X github.com/bakiatmaca/preppy/preppy/internal/version.Version=1.2.3" ./cmd/...
var Version = "0.0.0-dev"
