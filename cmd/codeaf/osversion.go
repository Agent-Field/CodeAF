package main

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	osVersionOnce sync.Once
	osVersionWord string
)

// osVersion is this computer's operating system release as the system itself
// names it ("15.2" on macOS, the os-release PRETTY_NAME on Linux), read once
// per process. "" is unknown: nothing is guessed from the kernel or the build.
func osVersion() string {
	osVersionOnce.Do(func() {
		switch runtime.GOOS {
		case "darwin":
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, "/usr/bin/sw_vers", "-productVersion").Output()
			if err == nil {
				osVersionWord = strings.TrimSpace(string(out))
			}
		case "linux":
			osVersionWord = osReleasePretty("/etc/os-release")
		}
	})
	return osVersionWord
}

// osReleasePretty is the PRETTY_NAME of an os-release file, unquoted.
func osReleasePretty(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		if v, ok := strings.CutPrefix(scan.Text(), "PRETTY_NAME="); ok {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}
