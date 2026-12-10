package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsFactoryAndChatListenWithLongRuntimeBase(t *testing.T) {
	base, err := os.MkdirTemp(os.TempDir(), "rt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	const baseLength = 76
	if len(base) >= baseLength {
		t.Skipf("the temporary fixture base is already %d bytes", len(base))
	}
	base = filepath.Join(base, strings.Repeat("r", baseLength-len(base)-1))
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	previous := factoryRunnerRuntimeDefault
	factoryRunnerRuntimeDefault = base
	t.Cleanup(func() { factoryRunnerRuntimeDefault = previous })
	t.Setenv(factoryRunnerRuntimeEnv, "")

	root := t.TempDir()
	stop, err := serveAppFactoryDiscovery(root, factoryTarget{url: "http://127.0.0.1:1234", token: "fixture"})
	if err != nil {
		t.Fatalf("factory discovery listen: %v", err)
	}
	t.Cleanup(stop)
	got, err := appFactoryDiscovery(root)
	if err != nil || got.Token != "fixture" {
		t.Fatalf("factory discovery round trip = %+v, %v", got, err)
	}

	path, err := appChatStartSocket(root)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("chat receiver listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
}
