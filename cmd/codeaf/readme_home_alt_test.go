package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestReadmeHomeImageAltHasNoRetiredPanels(t *testing.T) {
	readmePath := filepath.Join("..", "..", "README.md")
	data, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}

	re := regexp.MustCompile(`<img\s+[^>]*src="assets/readme/screens/home\.webp"[^>]*alt="([^"]*)"`)
	match := re.FindSubmatch(data)
	if len(match) < 2 {
		t.Fatal("README.md is missing alt text for assets/readme/screens/home.webp")
	}
	alt := strings.ToLower(string(match[1]))

	for _, retired := range []string{"scheduled"} {
		if strings.Contains(alt, retired) {
			t.Errorf("Home screenshot alt text still names retired panel %q: %q", retired, alt)
		}
	}

	for _, required := range []string{
		"needs you",
		"unread",
		"where you were",
		"running",
		"projects",
		"spend",
		"since you left",
		"standing",
	} {
		if !strings.Contains(alt, required) {
			t.Errorf("Home screenshot alt text omits expected panel %q: %q", required, alt)
		}
	}
}
