package main

import (
	"fmt"
	"log"
	"sync"
)

// mediaNoticed holds every media notice this process has already logged.
var mediaNoticed sync.Map

// logMediaOnce logs a media resolver notice the first time this process sees
// it. The resolver runs for every step and turn, so the same stale slot or
// incapable pin was logged again every few seconds: a hosted runner wrote three
// identical lines per step, all day, and buried everything else in its log.
// The notice still says which model and rung once; a different model or rung is
// a different notice and is logged.
func logMediaOnce(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	if _, seen := mediaNoticed.LoadOrStore(line, struct{}{}); seen {
		return
	}
	log.Print(line)
}
