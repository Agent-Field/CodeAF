package serve

import "strings"

// deviceOS names the operating system in a sign-in's device label (the
// User-Agent captured at sign-in), or "" when the label does not say. The
// codeaf app sends "codeaf-app (<GOOS>)"; browsers send their usual agents.
func deviceOS(label string) string {
	l := strings.ToLower(label)
	switch {
	case strings.Contains(l, "iphone"), strings.Contains(l, "ipad"), strings.Contains(l, "(ios"):
		return "ios"
	case strings.Contains(l, "android"):
		return "android"
	case strings.Contains(l, "macintosh"), strings.Contains(l, "mac os"), strings.Contains(l, "(darwin"):
		return "macos"
	case strings.Contains(l, "windows"):
		return "windows"
	case strings.Contains(l, "cros"):
		return "chromeos"
	case strings.Contains(l, "linux"), strings.Contains(l, "x11"):
		return "linux"
	}
	return ""
}

// deviceKind says whether the sign-in came from the codeaf app, a browser,
// or something else.
func deviceKind(label string) string {
	switch l := strings.ToLower(label); {
	case strings.HasPrefix(l, "codeaf-app"):
		return "app"
	case strings.HasPrefix(l, "mozilla/"):
		return "web"
	}
	return "other"
}
