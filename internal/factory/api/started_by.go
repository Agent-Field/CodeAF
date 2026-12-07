package api

import "github.com/Agent-Field/codeaf/internal/factory"

// cloneJobStart copies a job's start, so a payload never shares it with the
// item it was read from.
func cloneJobStart(s *factory.JobStart) *factory.JobStart {
	if s == nil {
		return nil
	}
	c := *s
	return &c
}
