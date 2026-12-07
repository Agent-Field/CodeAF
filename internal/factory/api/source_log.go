package api

import "github.com/Agent-Field/codeaf/internal/factory/store"

// SourceLog is GET /v1/sources/{name}/log: one source's recent reads and
// write-backs, newest last, and this week's counts (operator only).
type SourceLog struct {
	Source string              `json:"source"`
	Reads  []store.SourceRead  `json:"reads"`
	Writes []store.SourceWrite `json:"writes"`
	Week   store.SourceWeek    `json:"week"`
}
