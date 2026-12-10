//go:build !windows

package main

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
)

func defaultFactoryRunnerRuntime() string { return "/tmp" }

func platformFactoryRunnerSocket(base string, hash [32]byte) (string, error) {
	const limit = 99
	name := hex.EncodeToString(hash[:16]) + ".sock"
	userDir := "codeaf-runners-" + strconv.Itoa(os.Getuid())
	runtimeDir := filepath.Join(base, userDir)
	if len(filepath.Join(runtimeDir, name)) > limit {
		reportFactoryRunnerFallback(base, limit)
		runtimeDir = filepath.Join(factoryRunnerRuntimeDefault, userDir)
	}
	if err := os.MkdirAll(runtimeDir, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(runtimeDir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("factory runner runtime directory is not private")
	}
	if err := os.Chmod(runtimeDir, 0700); err != nil {
		return "", err
	}
	return filepath.Join(runtimeDir, name), nil
}
