package run

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// goTestResult is Go verbose output's line for a test's end.
var goTestResult = regexp.MustCompile(`^--- (PASS|FAIL|SKIP): (\S+) \(([0-9.]+)s\)$`)

// goTestStart is Go verbose output's line naming the test that speaks next.
var goTestStart = regexp.MustCompile(`^=== (?:RUN|CONT|NAME) +(\S+)$`)

// failedAt is a test's own report line: file.go:line: message.
var failedAt = regexp.MustCompile(`^\s*([\w./-]+\.go:[0-9]+): `)

// tapCase is a TAP result line naming its test.
var tapCase = regexp.MustCompile(`^(not )?ok [0-9]+(?: +-)? *([^#]*?)\s*(#.*)?$`)

// ReadTestCases reads each test a check's output named: Go verbose or JSON, and
// TAP. A test's failure line is the first file:line it reported, and only
// for a failure. Output that names no test gives none.
func ReadTestCases(output string) []factory.TestCase {
	var cases []factory.TestCase
	var keys []string // each case's key into where
	where := map[string]string{}
	cur := ""
	note := func(key, line string) {
		if m := failedAt.FindStringSubmatch(line); m != nil && where[key] == "" && key != "" {
			where[key] = m[1]
		}
	}
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if m := goTestStart.FindStringSubmatch(line); m != nil {
			cur = m[1]
			continue
		}
		if m := goTestResult.FindStringSubmatch(line); m != nil {
			s, _ := strconv.ParseFloat(m[3], 64)
			cases, keys = append(cases, factory.TestCase{Name: m[2], Verdict: verdictOf(m[1]), Seconds: s}), append(keys, m[2])
			// A parallel test's report lines follow its end line.
			cur = m[2]
			continue
		}
		if strings.HasPrefix(line, "{") {
			var event struct {
				Action, Package, Test, Output string
				Elapsed                       float64
			}
			if json.Unmarshal([]byte(line), &event) != nil || event.Test == "" {
				continue
			}
			key := event.Package + "\x00" + event.Test
			switch event.Action {
			case "output":
				note(key, event.Output)
			case "pass", "fail", "skip":
				cases, keys = append(cases, factory.TestCase{Package: event.Package, Name: event.Test, Verdict: verdictOf(strings.ToUpper(event.Action)), Seconds: event.Elapsed}), append(keys, key)
			}
			continue
		}
		if m := tapCase.FindStringSubmatch(line); m != nil && strings.TrimSpace(m[2]) != "" {
			verdict := factory.TestPassed
			switch {
			case strings.Contains(strings.ToLower(m[3]), "skip"):
				verdict = factory.TestSkipped
			case m[1] != "":
				verdict = factory.TestFailed
			}
			cases, keys = append(cases, factory.TestCase{Name: strings.TrimSpace(m[2]), Verdict: verdict}), append(keys, "")
			continue
		}
		// A test's own lines are indented under it.
		if strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t") {
			note(cur, raw)
		}
	}
	for i := range cases {
		if at := where[keys[i]]; cases[i].Verdict == factory.TestFailed && len(at) <= factory.TestCaseWhereMost {
			cases[i].Where = at
		}
	}
	if len(cases) == 0 {
		return nil
	}
	return factory.BoundTestCases(cases)
}

func verdictOf(word string) string {
	switch word {
	case "PASS":
		return factory.TestPassed
	case "FAIL":
		return factory.TestFailed
	default:
		return factory.TestSkipped
	}
}
