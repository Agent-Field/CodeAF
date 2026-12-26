package bare

import (
	"context"
	"encoding/json"
	"path/filepath"
)

// LocalSearchTools keeps search inside cwd and in process, even on hosts
// with external search programs installed. No directory is read until a call.
func LocalSearchTools(cwd string) []Tool {
	caps := DefaultCaps()
	grep := newGrepToolUsing(cwd, caps, "", false)
	grep.Description = grepFallbackDescription(caps)
	find := findTool(cwd, caps, true)
	find.Description = findFallbackDescription(caps)
	tools := []Tool{grep, find, newLsTool(cwd, caps)}
	for i := range tools {
		run := tools[i].Execute
		tools[i].Execute = func(ctx context.Context, args json.RawMessage) (string, bool, error) {
			var p struct {
				Path *string `json:"path"`
			}
			if err := json.Unmarshal(args, &p); err != nil {
				return err.Error(), true, nil
			}
			if p.Path != nil {
				path := resolveToCwd(*p.Path, cwd)
				rel, err := filepath.Rel(cwd, path)
				if err != nil || !filepath.IsLocal(rel) {
					return "Search inside the workspace only", true, nil
				}
				real, err := filepath.EvalSymlinks(path)
				if err != nil {
					return err.Error(), true, nil
				}
				rel, err = filepath.Rel(cwd, real)
				if err != nil || !filepath.IsLocal(rel) {
					return "Search inside the workspace only", true, nil
				}
			}
			return run(ctx, args)
		}
	}
	return tools
}
