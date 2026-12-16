// SPDX-License-Identifier: GPL-2.0-or-later

// Package redact removes secrets from command lines before they are written
// to disk (specs/record FR-209) and maps serial device paths to their stable
// /dev/serial/by-id/ names (FR-211). It is pure: no file system, no bus.
package redact

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Mask replaces every masked value.
const Mask = "***"

// secretNames is the FR-209 table: an option, or a NAME=value argument,
// whose name contains one of these (case-insensitive) has its value
// masked. Substring matching masks more than needed (e.g. --author,
// --compass); for secrets that is the safe side.
var secretNames = []string{
	"password", "passwd", "pass", "token", "secret", "apikey", "api-key", "api_key", "auth",
	"credential", "cookie", "bearer", "private-key", "privatekey", "private_key", "access-key", "access_key",
}

// secretExact are option names (without dashes) that are masked only when
// they match exactly: as substrings they would hit ordinary options.
var secretExact = []string{"key", "otp"}

// userOptions are the options whose value is user:password (curl -u,
// --user, --proxy-user); the part after the first ":" is masked.
var userOptions = []string{"-u", "--user", "--proxy-user", "-U"}

// shortPassTools take the password glued to -p (mysql -pSECRET) or, for
// sshpass, as the next argument (sshpass -p SECRET).
var shortPassTools = []string{"mysql", "mysqldump", "mysqladmin", "mariadb", "mariadb-dump", "mariadb-admin", "sshpass"}

// urlCredentials matches scheme://user:password@ anywhere in an argument;
// group 1 is everything before the password's colon. The password runs to
// the last "@" before the path, so an unescaped "@" in it is masked too.
var urlCredentials = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://[^/@:\s]*):[^/\s]*@`)

// urlToken matches scheme://TOKEN@ where the user part has no password but
// looks like a token (16 or more token characters, e.g. a GitHub token);
// short user names such as git@ are kept.
var urlToken = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[A-Za-z0-9_\-.~]{16,}@`)

// urlQuery matches a secret query parameter (?token=…, &access_token=…).
var urlQuery = regexp.MustCompile(`(?i)([?&;](?:access_token|refresh_token|id_token|token|auth|api_key|apikey|key|secret|client_secret|password|passwd|sig|signature|x-amz-signature|x-amz-credential|code)=)[^&#\s]*`)

// header matches an HTTP header whose value is a credential, in a -H value
// or anywhere in an argument (--header=Authorization: …).
var header = regexp.MustCompile(`(?i)\b((?:proxy-)?authorization|cookie|set-cookie|x-api-key|x-auth-token|private-token)(\s*:\s*)\S.*`)

// envAssign is a NAME=value argument (env FOO=bar cmd, make TOKEN=…).
var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Argv returns a copy of argv with secrets replaced by Mask (FR-209):
//   - --name=value and --name value (the next argument, unless it is a
//     long option) for names of the secretNames / secretExact tables;
//   - NAME=value arguments whose NAME is in secretNames;
//   - the password of -u/--user user:password;
//   - -pSECRET and sshpass -p SECRET of shortPassTools;
//   - credential HTTP headers (Authorization: …, Cookie: …);
//   - URL passwords (scheme://user:password@), token-like URL users
//     (scheme://TOKEN@) and secret query parameters (?token=…).
func Argv(argv []string) []string {
	if argv == nil {
		return nil
	}
	out := make([]string, len(argv))
	passTool := len(argv) > 0 && slices.Contains(shortPassTools, path.Base(argv[0]))
	maskNext, userNext := false, false
	for i, a := range argv {
		switch {
		case maskNext && !strings.HasPrefix(a, "--"):
			out[i] = Mask
			maskNext, userNext = false, false
			continue
		case userNext && !strings.HasPrefix(a, "-"):
			out[i] = maskUser(a)
			maskNext, userNext = false, false
			continue
		}
		maskNext, userNext = false, false
		name, value, hasValue := strings.Cut(a, "=")
		switch {
		case i > 0 && passTool && a == "-p" && path.Base(argv[0]) == "sshpass":
			out[i] = a
			maskNext = true
		case i > 0 && passTool && strings.HasPrefix(a, "-p") && len(a) > 2 && !strings.HasPrefix(a, "--"):
			out[i] = "-p" + Mask
		case isSecretOption(name):
			if hasValue {
				out[i] = name + "=" + Mask
			} else {
				out[i] = a
				maskNext = true
			}
		case slices.Contains(userOptions, name):
			if hasValue {
				out[i] = name + "=" + maskUser(value)
			} else {
				out[i] = a
				userNext = true
			}
		case hasValue && envAssign.MatchString(name) && secretName(name):
			out[i] = name + "=" + Mask
		default:
			out[i] = maskString(a)
		}
	}
	return out
}

// maskString masks the secrets that can be inside any argument: headers
// and URL credentials.
func maskString(a string) string {
	a = header.ReplaceAllString(a, "${1}${2}"+Mask)
	a = urlCredentials.ReplaceAllString(a, "${1}:"+Mask+"@")
	a = urlToken.ReplaceAllString(a, "${1}"+Mask+"@")
	return urlQuery.ReplaceAllString(a, "${1}"+Mask)
}

// maskUser masks the password of user:password; a value without ":" is
// kept (curl then asks for the password).
func maskUser(v string) string {
	if u, _, ok := strings.Cut(v, ":"); ok {
		return u + ":" + Mask
	}
	return v
}

// isSecretOption reports whether s is an option (-x, --x) whose name
// contains a name of the FR-209 table or is one of secretExact.
func isSecretOption(s string) bool {
	name := strings.TrimLeft(s, "-")
	if name == s || name == "" {
		return false
	}
	return secretName(name) || slices.Contains(secretExact, strings.ToLower(name))
}

// secretName reports whether name contains a name of secretNames.
func secretName(name string) bool {
	name = strings.ToLower(name)
	for _, n := range secretNames {
		if strings.Contains(name, n) {
			return true
		}
	}
	return false
}

// serialDevice is the FR-211 table of kernel serial device names that have
// /dev/serial/by-id/ links (USB serial adapters and CDC ACM devices).
var serialDevice = regexp.MustCompile(`^/dev/tty(?:USB|ACM)[0-9]+$`)

// IsSerialDevice reports whether p is a serial device path of the FR-211
// table.
func IsSerialDevice(p string) bool { return serialDevice.MatchString(p) }

// Serial returns a copy of argv in which every serial device path, as a whole
// argument or as the value of --option=path, is replaced by its by-id path
// (FR-211). byID maps a device path to its /dev/serial/by-id/ path. Device
// paths without an entry are kept and returned in unmapped, in argv order;
// unmapped is nil when there are none.
func Serial(argv []string, byID map[string]string) (out, unmapped []string) {
	if argv == nil {
		return nil, nil
	}
	out = make([]string, len(argv))
	for i, a := range argv {
		prefix, dev := "", a
		if p, v, ok := strings.Cut(a, "="); ok && strings.HasPrefix(p, "-") {
			prefix, dev = p+"=", v
		}
		if !IsSerialDevice(dev) {
			out[i] = a
			continue
		}
		if id, ok := byID[dev]; ok {
			out[i] = prefix + id
			continue
		}
		out[i] = a
		unmapped = append(unmapped, dev)
	}
	return out, unmapped
}
