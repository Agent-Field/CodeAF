package serve

import "testing"

func TestDeviceOSReadsTheSignInLabel(t *testing.T) {
	for label, want := range map[string]string{
		"codeaf-app (darwin)":  "macos",
		"codeaf-app (linux)":   "linux",
		"codeaf-app (windows)": "windows",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15": "macos",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)":                "ios",
		"Mozilla/5.0 (Linux; Android 14; Pixel 8)":                              "android",
		"Mozilla/5.0 (X11; Linux x86_64)":                                       "linux",
		"Go-http-client/1.1":                                                    "",
		"this device":                                                           "",
	} {
		if got := deviceOS(label); got != want {
			t.Errorf("deviceOS(%q) = %q, want %q", label, got, want)
		}
	}
	if deviceKind("codeaf-app (darwin)") != "app" || deviceKind("Mozilla/5.0 (X11)") != "web" || deviceKind("curl/8") != "other" {
		t.Fatal("device kind misread")
	}
}
