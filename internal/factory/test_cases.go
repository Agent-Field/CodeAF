package factory

import "slices"

// Test case verdicts, as a check's own output said them.
const (
	TestPassed  = "passed"
	TestFailed  = "failed"
	TestSkipped = "skipped"
)

// TestCasesMost bounds the cases one try keeps. Failures are kept first;
// [TestCounts] still gives the try's whole totals.
const TestCasesMost = 200

// TestCaseWhereMost bounds a failure's file:line.
const TestCaseWhereMost = 200

// TestCase is one test a check's command ran in one try, as its output named
// it: the test's name (and Go package when the output said it), its verdict,
// how long it took when the output said so, and for a failure the file and
// line it first reported failing at. Nothing here is guessed: a field the
// output did not say stays absent.
type TestCase struct {
	Package string  `json:"package,omitempty"`
	Name    string  `json:"name"`
	Verdict string  `json:"verdict"`
	Seconds float64 `json:"seconds,omitempty"`
	Where   string  `json:"where,omitempty"`
}

// BoundTestCases keeps at most [TestCasesMost] cases in their run order,
// failures before the rest when there are more.
func BoundTestCases(cases []TestCase) []TestCase {
	if len(cases) <= TestCasesMost {
		return cases
	}
	keep := make([]bool, len(cases))
	n := 0
	for _, verdict := range []string{TestFailed, ""} {
		for i, c := range cases {
			if n == TestCasesMost {
				break
			}
			if !keep[i] && (verdict == "" || c.Verdict == verdict) {
				keep[i] = true
				n++
			}
		}
	}
	out := make([]TestCase, 0, n)
	for i, c := range cases {
		if keep[i] {
			out = append(out, c)
		}
	}
	return out
}

// CloneTestCases is a copy of cases, nil for none.
func CloneTestCases(cases []TestCase) []TestCase {
	if len(cases) == 0 {
		return nil
	}
	return slices.Clone(cases)
}
