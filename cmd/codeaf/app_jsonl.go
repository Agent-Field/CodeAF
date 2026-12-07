package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"sync"
)

// localLedgerMu guards the small append-only JSON line files the engine keeps
// in the profile (shared copies, role starts).
var localLedgerMu sync.Mutex

// appendJSONLine adds v as one line; a failure is the caller's to ignore.
func appendJSONLine(path string, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	localLedgerMu.Lock()
	defer localLedgerMu.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(line, '\n'))
	return err
}

// readJSONLines calls keep with each line that decodes; a missing file is
// none.
func readJSONLines[T any](path string, keep func(T)) error {
	localLedgerMu.Lock()
	defer localLedgerMu.Unlock()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		var v T
		if json.Unmarshal(scan.Bytes(), &v) == nil {
			keep(v)
		}
	}
	return scan.Err()
}
