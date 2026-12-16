// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/extdirs"
	"github.com/bakiatmaca/preppy/preppy/internal/extenable"
	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
)

// shellCallTimeout bounds one call to GNOME Shell. Each call has its own
// timeout, so the time the user takes to answer does not count.
const shellCallTimeout = 5 * time.Second

// extensionOffer runs the FR-409 check before ppsave start and pprestore:
// it offers to enable a disabled extension. It never changes the command's
// result. Tests replace it.
var extensionOffer = func(yes bool, in io.Reader, out, errOut io.Writer) {
	conn, err := bus.ConnectSession()
	if err != nil {
		return // the command reports the bus error itself
	}
	defer conn.Close()
	_, sys := extdirs.System(os.DirFS("/"), os.Getenv, shellclient.ExtensionUUID)
	extenable.Offer(context.Background(), shellAPI{bus.ConnCaller{Conn: conn}}, extenable.Env{
		Interactive: isTerminal(os.Stdin) && isTerminal(os.Stdout),
		Yes:         yes,
		SystemCopy:  sys,
		Ask:         func(q string) bool { return ask(q, in, out) },
		Out:         out,
		ErrOut:      errOut,
	})
}

// shellAPI is org.gnome.Shell.Extensions for the extension's uuid
// (extenable.Shell).
type shellAPI struct{ c bus.Caller }

func (s shellAPI) call(ctx context.Context, method string) ([]any, error) {
	ctx, cancel := context.WithTimeout(ctx, shellCallTimeout)
	defer cancel()
	return s.c.Call(ctx, shellclient.ShellBusName, shellclient.ShellPath,
		shellclient.ShellExtensionsInterface+"."+method, 0, shellclient.ExtensionUUID)
}

func (s shellAPI) Info(ctx context.Context) (map[string]dbus.Variant, error) {
	body, err := s.call(ctx, "GetExtensionInfo")
	if err != nil {
		return nil, err
	}
	if len(body) == 1 {
		if info, ok := body[0].(map[string]dbus.Variant); ok {
			return info, nil
		}
	}
	return nil, fmt.Errorf("GetExtensionInfo: unexpected reply")
}

func (s shellAPI) Enable(ctx context.Context) (bool, error) {
	body, err := s.call(ctx, "EnableExtension")
	if err != nil {
		return false, err
	}
	if len(body) == 1 {
		if ok, isBool := body[0].(bool); isBool {
			return ok, nil
		}
	}
	return false, fmt.Errorf("EnableExtension: unexpected reply")
}

// ask prints q on out and reads one answer line from in. It reads byte by
// byte so that pprestore's later "Continue?" question still gets the next
// line of in.
func ask(q string, in io.Reader, out io.Writer) bool {
	fmt.Fprint(out, q)
	var line []byte
	b := make([]byte, 1)
	for {
		n, err := in.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				break
			}
			line = append(line, b[0])
		}
		if err != nil {
			fmt.Fprintln(out) // EOF: end the question line
			break
		}
	}
	return confirmed(string(line))
}

// isTerminal reports whether f is a character device (a terminal).
func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
