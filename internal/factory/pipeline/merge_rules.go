package pipeline

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"gopkg.in/yaml.v3"
)

// mergeRulesShape is the one sentence a malformed merge.rules is refused with.
const mergeRulesShape = "merge.rules is a list of {name, max_size?, paths?}: max_size one of xs, s, m, l, xl, and paths a list of path rules such as docs/"

// mergeRulesOf reads merge.rules: named conditions auto-merge also needs one
// of ([factory.MergeRule]). Each has a name of its own; the rest is optional.
func mergeRulesOf(n *yaml.Node) ([]factory.MergeRule, string) {
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil, mergeRulesShape
	}
	if len(n.Content) > factory.MergeRulesMost {
		return nil, fmt.Sprintf("merge.rules names at most %d rules", factory.MergeRulesMost)
	}
	var out []factory.MergeRule
	for _, item := range n.Content {
		if item.Kind != yaml.MappingNode {
			return nil, mergeRulesShape
		}
		var rule factory.MergeRule
		for i := 0; i+1 < len(item.Content); i += 2 {
			key, _ := scalar(item.Content[i])
			val := item.Content[i+1]
			switch key {
			case "name":
				s, ok := scalar(val)
				if !ok {
					return nil, mergeRulesShape
				}
				rule.Name = strings.TrimSpace(s)
			case "max_size":
				s, ok := scalar(val)
				size := strings.ToLower(strings.TrimSpace(s))
				if !ok || !slices.Contains(factory.MergeSizes, size) {
					return nil, "merge.rules: max_size is one of xs, s, m, l, xl"
				}
				rule.MaxSize = size
			case "paths":
				paths, probs, ok := stringList(val)
				if !ok || len(probs) > 0 || len(paths) == 0 {
					return nil, "merge.rules: paths is a list of path rules such as docs/"
				}
				for _, p := range paths {
					if bad := mergeRulePathProblem(p); bad != "" {
						return nil, bad
					}
				}
				rule.Paths = paths
			default:
				return nil, mergeRulesShape
			}
		}
		switch {
		case rule.Name == "":
			return nil, "merge.rules: each rule has a name, such as small and green"
		case len(rule.Name) > factory.MergeRuleNameMost || strings.ContainsAny(rule.Name, "\x00\n\r"):
			return nil, fmt.Sprintf("merge.rules: a name is one line of at most %d bytes", factory.MergeRuleNameMost)
		}
		for _, have := range out {
			if strings.EqualFold(have.Name, rule.Name) {
				return nil, "merge.rules names " + rule.Name + " twice"
			}
		}
		out = append(out, rule)
	}
	return out, ""
}

// mergeRulePathProblem is why p cannot be a merge rule's path, or "".
func mergeRulePathProblem(p string) string {
	p = strings.TrimSpace(p)
	switch {
	case len(p) > 200:
		return "merge.rules: a path is at most 200 bytes"
	case strings.ContainsAny(p, "\x00\n\r"):
		return "merge.rules: a path is one line"
	case slices.Contains(strings.Split(p, "/"), ".."):
		return "merge.rules: a path has no .. segment"
	}
	return ""
}

// mergeRuleKey is one merge rule as a file writes it.
type mergeRuleKey struct {
	Name    string   `yaml:"name"`
	MaxSize string   `yaml:"max_size,omitempty"`
	Paths   []string `yaml:"paths,omitempty"`
}

func mergeRuleKeys(rules []factory.MergeRule) []mergeRuleKey {
	var out []mergeRuleKey
	for _, r := range rules {
		out = append(out, mergeRuleKey{Name: r.Name, MaxSize: r.MaxSize, Paths: r.Paths})
	}
	return out
}
