package main

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// hostOSVersion is this computer's OS as a person names it ("macOS 15.2",
// "Ubuntu 24.04.1 LTS"), read once per process; "" when it cannot be read.
var hostOSVersion = sync.OnceValue(func() string {
	switch runtime.GOOS {
	case "darwin":
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "sw_vers", "-productVersion").Output()
		if err != nil {
			return ""
		}
		return macOSVersion(string(out))
	case "linux":
		raw, err := os.ReadFile("/etc/os-release")
		if err != nil {
			return ""
		}
		return osReleaseName(string(raw))
	}
	return ""
})

func macOSVersion(productVersion string) string {
	if v := strings.TrimSpace(productVersion); v != "" {
		return "macOS " + v
	}
	return ""
}

// osReleaseName is PRETTY_NAME from an os-release file, else NAME VERSION_ID.
func osReleaseName(raw string) string {
	fields := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			fields[key] = strings.Trim(value, `"'`)
		}
	}
	if fields["PRETTY_NAME"] != "" {
		return fields["PRETTY_NAME"]
	}
	return strings.TrimSpace(fields["NAME"] + " " + fields["VERSION_ID"])
}
