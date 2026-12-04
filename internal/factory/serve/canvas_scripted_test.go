package serve

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
)

// scriptedCanvas is a stand-in for the `canvas` program: a shell script that
// keeps every request it is sent and answers each from a fixed table. It lets
// the server's own rules about a canvas (who the author is, what a search
// costs, which lock is held) be tested on a machine with no canvas-core, and
// lets a test read exactly what the server asked canvas-core.
type scriptedCanvas struct {
	t    *testing.T
	dir  string
	side *canvasrpc.Sidecar
}

// newScriptedCanvas answers, for each "cmd" in answers, that JSON; any other
// request is answered {}. While the hold file exists a request waits.
func newScriptedCanvas(t *testing.T, root string, answers map[string]string) *scriptedCanvas {
	t.Helper()
	var cases []scriptedCase
	for cmd, answer := range answers {
		cases = append(cases, scriptedCase{has: []string{`"cmd":"` + cmd + `"`}, answer: answer})
	}
	return newScriptedCanvasCases(t, root, cases)
}

// scriptedCase answers a request that holds every string of has, in that
// order. The first case that fits answers, so a narrower one goes first.
type scriptedCase struct {
	has    []string
	answer string
}

// newScriptedCanvasCases is a stand-in that also answers the `canvas` command
// line, which the organization's agent door runs (canvasrpc.CommandAs). An rpc
// request is matched as it was sent. A command line is matched, and kept in
// the log, as {"cmd":"cli","argv":"<the words after canvas>","viewer":"<who it
// was run for>"}, so a test can say what `marks ID` answers and read whether a
// flag reached the program.
func newScriptedCanvasCases(t *testing.T, root string, answers []scriptedCase) *scriptedCanvas {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in canvas program is a shell script")
	}
	dir := t.TempDir()
	var cases strings.Builder
	for _, c := range answers {
		if strings.ContainsAny(strings.Join(c.has, "")+c.answer, "'") {
			t.Fatalf("a scripted answer may not hold a single quote: %v", c.has)
		}
		cases.WriteString("  *")
		for _, part := range c.has {
			cases.WriteString("'" + part + "'*")
		}
		cases.WriteString(") printf '%s' '" + c.answer + "' ;;\n")
	}
	script := "#!/bin/sh\nreq=$(cat)\n" +
		"if [ \"$1\" != rpc ]; then shift 2; req=\"{\\\"cmd\\\":\\\"cli\\\",\\\"argv\\\":\\\"$*\\\",\\\"viewer\\\":\\\"$" + canvasrpc.ViewerEnv + "\\\"}\"; fi\n" +
		"printf '%s\\n' \"$req\" >> '" + filepath.Join(dir, "log") + "'\n" +
		"while [ -e '" + filepath.Join(dir, "hold") + "' ]; do sleep 0.02; done\n" +
		"case \"$req\" in\n" + cases.String() + "  *) printf '{}' ;;\nesac\n"
	bin := filepath.Join(dir, "canvas")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return &scriptedCanvas{t: t, dir: dir, side: canvasrpc.New(bin, root)}
}

// hold makes every request wait until the returned func is called.
func (c *scriptedCanvas) hold() (release func()) {
	c.t.Helper()
	path := filepath.Join(c.dir, "hold")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		c.t.Fatal(err)
	}
	return func() { _ = os.Remove(path) }
}

// asked is every request sent so far whose "cmd" is cmd ("" for all), oldest first.
func (c *scriptedCanvas) asked(cmd string) []map[string]any {
	c.t.Helper()
	f, err := os.Open(filepath.Join(c.dir, "log"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		c.t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	lines := bufio.NewScanner(f)
	lines.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for lines.Scan() {
		var req map[string]any
		if json.Unmarshal(lines.Bytes(), &req) != nil {
			continue
		}
		if cmd == "" || req["cmd"] == cmd {
			out = append(out, req)
		}
	}
	return out
}
