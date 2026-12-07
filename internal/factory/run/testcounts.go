package run

import "github.com/Agent-Field/codeaf/internal/factory"

// testCounts is [factory.ParseTestCounts]: explicit outcomes only.
func testCounts(output string) *factory.TestCounts {
	return factory.ParseTestCounts(output)
}
