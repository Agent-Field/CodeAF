package main

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"github.com/Agent-Field/codeaf/internal/localipc"
)

func defaultFactoryRunnerRuntime() string {
	base, _ := os.UserCacheDir()
	return base
}

func platformFactoryRunnerSocket(base string, hash [32]byte) (string, error) {
	const limit = 107
	const soloSuffix = ".solo"
	address := func(base string) string {
		if !filepath.IsAbs(base) || filepath.Dir(base) == filepath.Clean(base) {
			return ""
		}
		path := filepath.Join(base, "codeaf-runners--1", hex.EncodeToString(hash[:16])+".sock")
		if len(path)+len(soloSuffix) <= limit {
			return path
		}
		// The solo discovery socket appends a suffix to the same address.
		name := base64.RawURLEncoding.EncodeToString(hash[:12]) + ".sock"
		path = filepath.Join(localipc.ShortPath(base), "caf", name)
		if len(path)+len(soloSuffix) > limit {
			return ""
		}
		return path
	}
	path := address(base)
	if path == "" && base != factoryRunnerRuntimeDefault {
		reportFactoryRunnerFallback(base, limit)
		base = factoryRunnerRuntimeDefault
		path = address(base)
	}
	if path == "" {
		return "", errors.New("factory runner has no usable Windows socket directory; set CODEAF_FACTORY_RUNTIME_DIR to a short private path")
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	if err := localipc.CheckOwnedDir(base); err != nil {
		return "", err
	}
	if err := localipc.MakePrivateDir(filepath.Dir(path)); err != nil {
		return "", err
	}
	return path, nil
}
