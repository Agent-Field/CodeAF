package executor

import (
	"os"
	"slices"
	"strings"
)

// fence_seatbelt.go renders the fence (fence.go) as a macOS sandbox profile.
// It is plain text, so it is built and tested on every system; only running
// it needs macOS (fence_darwin.go). Later rules win, so the read-only paths,
// the hidden paths and the refused sockets come after what they narrow.

// darwinTemp is the system's own temporary and per-user cache folders. They
// stay writable because the compilers and Xcode's tools keep their module
// caches there whatever TMPDIR says, and a cgo build that cannot write them
// fails. Nothing installed lives in them.
var darwinTemp = []string{"/private/tmp", "/private/var/folders"}

// keychainServices are the system services a keychain read goes through.
// Certificate trust (trustd) is not among them, so TLS keeps working.
var keychainServices = []string{"com.apple.SecurityServer", "com.apple.securityd", "com.apple.security.keychain-circle-notification"}

// fenceProfile is the whole profile for one fence.
func fenceProfile(f *Fence) string {
	writable := append(append([]string{f.Root, f.Tmp, f.Cache}, f.Writable...), darwinTemp...)
	parts := []string{
		"(version 1)",
		"(deny default)",
		runtimePlumbing,
		"(allow file-read*)",
		clause("allow file-write*", subpaths(writable...)+literals(devSinks...)),
		"(allow network*)",
	}
	if len(f.ReadOnly) > 0 {
		parts = append(parts, clause("deny file-write*", subpaths(f.ReadOnly...)))
	}
	if len(f.Hidden) > 0 {
		parts = append(parts, clause("deny file-read* file-write*", subpaths(f.Hidden...)))
		// A HIDDEN FOLDER'S NAMES STAY LISTABLE, as they are on Linux, so a
		// command that names a key by pattern (`cat ~/.ssh/id_*`) is refused
		// opening the key, and says so, rather than told it does not exist.
		// Folders only: the same grant on a hidden FILE would open the file.
		if dirs := existingDirs(f.Hidden); len(dirs) > 0 {
			parts = append(parts, clause("allow file-read-data file-read-metadata", literals(dirs...)))
		}
	}
	// A CLOSED FOLDER'S OPEN ENTRIES ARE OPENED AGAIN after it is denied by
	// its path: read, then written where the step writes (its checkout, its
	// receipts), then narrowed again by the read-only and hidden paths that
	// lie within them.
	if len(f.Reopened) > 0 {
		parts = append(parts, clause("allow file-read*", subpaths(f.Reopened...)))
		var write, readOnly, hidden []string
		for _, w := range writable {
			if pathInAny(w, f.Closed) && pathInAny(w, f.Reopened) {
				write = append(write, w)
			}
		}
		for _, ro := range f.ReadOnly {
			if pathInAny(ro, f.Reopened) {
				readOnly = append(readOnly, ro)
			}
		}
		for _, h := range f.Hidden {
			if !slices.Contains(f.Closed, h) && pathInAny(h, f.Reopened) {
				hidden = append(hidden, h)
			}
		}
		if len(write) > 0 {
			parts = append(parts, clause("allow file-write*", subpaths(write...)))
		}
		if len(readOnly) > 0 {
			parts = append(parts, clause("deny file-write*", subpaths(readOnly...)))
		}
		if len(hidden) > 0 {
			parts = append(parts, clause("deny file-read* file-write*", subpaths(hidden...)))
		}
	}
	if len(f.Sockets) > 0 {
		parts = append(parts, clause("deny network-outbound", socketFilters(f.Sockets)))
		parts = append(parts, clause("deny file-read* file-write*", literals(f.Sockets...)))
	}
	parts = append(parts, clause("deny mach-lookup", globalNames(keychainServices)))
	parts = append(parts, headlessBrowser)
	return strings.Join(parts, "\n") + "\n"
}

// headlessBrowser is what a headless Chrome or Chromium needs beyond the
// runtime plumbing to start inside the fence (t-fif7: a step's proof could
// never take a screenshot or measure fps). Its browser process registers one
// Mach service of its own, `<bundle id>.MachPortRendezvousServer.<pid>`, and
// hands its child processes their ports through it; without the registration
// it aborts at launch. It reads its own children's process info. Both are
// scoped: only that one service name, only processes in this same sandbox. No
// file, network or other service rule changes: the browser writes only where
// the step may (its profile goes in the step's own folders) and the
// `codeaf browser` helper opens only files and localhost.
const headlessBrowser = `(allow mach-register
    (global-name-regex #"\.MachPortRendezvousServer\.[0-9]+$"))
(allow process-info* (target same-sandbox))`

func socketFilters(paths []string) string {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString("    (remote unix-socket (path-literal " + quote(p) + "))\n")
	}
	return b.String()
}

func globalNames(names []string) string {
	var b strings.Builder
	for _, n := range names {
		b.WriteString("    (global-name " + quote(n) + ")\n")
	}
	return b.String()
}

// existingDirs is the paths that are folders now.
func existingDirs(paths []string) []string {
	var out []string
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			out = append(out, p)
		}
	}
	return out
}
