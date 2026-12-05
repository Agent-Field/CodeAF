package preflight

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Agent-Field/codeaf/internal/inventory"
)

// serialLocalFor is LocalFor as it was written when every tool's version was
// asked for one after another, kept verbatim as the ORACLE the new code is held
// to: the same machine, inventory and path must give the same value from both.
// It is never called by the product.
func serialLocalFor(inv inventory.Inventory, pathList string) Capabilities {
	c := Capabilities{
		Platform: Platform{OS: runtime.GOOS, Arch: runtime.GOARCH},
		Tools:    map[string]string{},
		Services: map[string]string{},
		GPU:      localGPU(),
	}
	for _, name := range lookupNames(inv) {
		if path, ok := inventory.Resolve(name, pathList); ok {
			c.Tools[name] = inventory.Version(name, path)
		}
	}
	for _, name := range append(serviceBinaries, serviceNames(inv)...) {
		if v, ok := c.Tools[name]; ok {
			c.Services[name] = v
		}
	}
	return c
}

// fakeTools writes each script as an executable of that name in a new folder
// and returns the folder. A script is the body of a /bin/sh program.
func fakeTools(t testing.TB, scripts map[string]string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}
	dir := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Not a test of anything: the numbers that say what the look at this computer
// costs, serial against together, on the real PATH and on a fixture whose tools
// each take a fixed time. `go test -run '^$' -bench LocalFor ./internal/preflight`
func BenchmarkLocalFor(b *testing.B) {
	used := inventory.Inventory{Tools: []inventory.Tool{{Name: "node"}, {Name: "npm"}, {Name: "git"}, {Name: "python3"}, {Name: "go"}}}
	path := os.Getenv("PATH")
	b.Run("this-computer/serial", func(b *testing.B) {
		for range b.N {
			serialLocalFor(used, path)
		}
	})
	b.Run("this-computer/together", func(b *testing.B) {
		for range b.N {
			LocalFor(used, path)
		}
	})

	scripts := map[string]string{}
	for _, name := range []string{"node", "npm", "pnpm", "yarn", "python", "python3", "pip", "go", "cargo", "rustc"} {
		scripts[name] = "sleep 0.05; echo 1.0"
	}
	fixture := fakeTools(b, scripts)
	b.Run("ten-tools-50ms-each/serial", func(b *testing.B) {
		for range b.N {
			serialLocalFor(used, fixture)
		}
	})
	b.Run("ten-tools-50ms-each/together", func(b *testing.B) {
		for range b.N {
			LocalFor(used, fixture)
		}
	})
}
