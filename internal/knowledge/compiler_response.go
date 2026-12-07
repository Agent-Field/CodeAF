package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Provider wire types stay at this boundary. Invalid primitive/reference types
// fail the batch instead of silently discarding saved source material.
type modelEvidence struct{ Source, Quote string }
type modelClaim struct {
	LocalID                       string `json:"local_id"`
	Text, Scope, Topic, Kind, Key string
	Evidence                      []modelEvidence
	Entities                      []string
}
type modelNote struct {
	ID, Title, Scope string
	Folder, Claims   []string
	Links            []struct{ Title, Scope, Reason string }
}
type modelRelation struct{ From, To, Kind, Reason string }
type modelAlias struct{ From, To string }
type modelParagraph struct {
	Text   string
	Claims []string
}
type modelSection struct {
	Heading    string
	Paragraphs []modelParagraph
}
type modelQuestion struct {
	Question, Why string
	Claims        []string
	SearchTerms   []string `json:"search_terms"`
}
type modelConflict struct {
	Claims []string
	Reason string
}
type modelCheck struct {
	ID, Reason                  string
	Supported, Useful, Grounded bool
}

// compilerAnswer names a role's answer: the key its JSON object is built
// around, and what that key holds. The validator requires the key unless it is
// optional ([validateCompilerResponse]); the ask after a malformed answer names
// it ([compilerRetryPrompt]), so a retry is told the role's own shape.
type compilerAnswer struct {
	key, holds string
	// also are further arrays the shape holds when it includes them.
	also     []string
	optional bool
}

var compilerAnswers = map[string]compilerAnswer{
	"update":               {key: "claims", holds: "an array"},
	"discover":             {key: "subjects", holds: "an array"},
	"organize_subjects":    {key: "subjects", holds: "an array"},
	"consolidate_subjects": {key: "groups", holds: "an array"},
	"curate_guide":         {key: "sections", holds: "an array"},
	"review_additions":     {key: "checks", holds: "an array"},
	"integrate_answers":    {key: "decisions", holds: "an array"},
	"merge_integration":    {key: "sections", holds: "an array"},
	"review_integration":   {key: "checks", holds: "an array", also: []string{"coverage"}},
	"understand":           {key: "sections", holds: "an array", also: []string{"questions", "conflicts"}},
	"review_understanding": {key: "checks", holds: "an array", also: []string{"questions", "conflicts"}, optional: true},
	"resolve_questions":    {key: "matches", holds: "an array"},
	"curate_questions":     {key: "keep", holds: "an array"},
	"frontier":             {key: "selected", holds: "an array"},
	"learner_step":         {key: "action", holds: "a string", also: []string{"sections", "gaps"}},
	"review_guide":         {key: "checks", holds: "an array", optional: true},
	"investigate":          {key: "answers", holds: "an array"},
	"review_answers":       {key: "checks", holds: "an array", optional: true},
	"compose":              {key: "notes", holds: "an array"},
	"review_articles":      {key: "checks", holds: "an array", optional: true},
	"audit_omissions":      {key: "omissions", holds: "an array"},
	"recall":               {key: "answer", holds: "a string", also: []string{"citations"}},
	"query":                {key: "terms", holds: "an array", also: []string{"notes"}},
}

func validateCompilerResponse(role string, result document) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	var target any
	switch role {
	case "update":
		target = &struct {
			Claims    []modelClaim
			Notes     []modelNote
			Relations []modelRelation
			Aliases   []modelAlias
		}{}
	case "discover", "organize_subjects":
		target = &struct {
			Subjects []struct {
				Title, Scope, Purpose, CreationReason string
				ExistingSubjectID                     string `json:"existing_subject_id"`
				Aliases, Notes, Folder                []string
			}
		}{}
	case "consolidate_subjects":
		target = &struct {
			Groups []struct {
				Members, Folder       []string
				Title, Scope, Purpose string
			}
		}{}
	case "curate_guide":
		target = &struct {
			Sections []struct {
				Heading    string
				Paragraphs []string
			}
		}{}
	case "review_additions":
		target = &struct{ Checks []modelCheck }{}
	case "integrate_answers":
		target = &struct {
			Decisions []struct{ ID, Action, Section, Heading, Reason string }
		}{}
	case "merge_integration":
		target = &struct {
			Sections []struct {
				Heading    string
				Paragraphs []struct {
					Text   string
					Inputs []string
				}
			}
		}{}
	case "review_integration":
		target = &struct {
			Checks []struct {
				ID, Reason        string
				Supported, Useful bool
			}
			Coverage []struct {
				ID, Reason string
				Preserved  bool
			}
		}{}
	case "understand":
		target = &struct {
			Sections  []modelSection
			Questions []modelQuestion
			Conflicts []modelConflict
		}{}
	case "review_understanding":
		target = &struct{ Checks, Questions, Conflicts []modelCheck }{}
	case "resolve_questions":
		target = &struct {
			Matches []struct {
				ID, Relation, Reason string
				Claims               []string
			}
		}{}
	case "curate_questions":
		target = &struct{ Keep []struct{ ID, Reason string } }{}
	case "frontier":
		target = &struct{ Selected []struct{ ID, Reason string } }{}
	case "learner_step":
		target = &struct {
			Action, Query, Source string
			Start, Length         int
			Sections              []struct {
				Heading    string
				Paragraphs []struct {
					Text           string
					Claims, Blocks []string
				}
			}
			Gaps []string
		}{}
	case "review_guide":
		target = &struct {
			Checks []struct {
				ID, Reason        string
				Supported, Useful bool
			}
		}{}
	case "investigate":
		target = &struct {
			Answers []struct {
				Question, Heading, Text string
				Claims                  []string
				Evidence                []modelEvidence
			}
		}{}
	case "review_answers":
		target = &struct {
			Checks []struct {
				Question, Reason    string
				Supported, Complete bool
			}
		}{}
	case "compose":
		target = &struct {
			Notes []struct {
				ID       string
				Sections []modelSection
			}
		}{}
	case "review_articles":
		target = &struct{ Checks []modelCheck }{}
	case "audit_omissions":
		target = &struct {
			Omissions []struct{ Source, Text, Quote, Reason string }
		}{}
	case "recall":
		target = &struct {
			Answer    string
			Citations []string
			Abstain   bool
		}{}
	case "query":
		target = &struct{ Terms, Notes []string }{}
	default:
		return fmt.Errorf("unknown native compiler role %q", role)
	}
	if err = json.Unmarshal(raw, target); err != nil {
		return errors.New("knowledge provider result has invalid field or reference types")
	}
	if answer := compilerAnswers[role]; answer.key != "" && !answer.optional {
		value, ok := result[answer.key]
		if !ok || value == nil {
			return errors.New("knowledge provider result is missing its required collection")
		}
	}
	return nil
}

func validateCompilerReferences(role string, payload, response document) error {
	if role == "review_additions" {
		return validateAdditionReview(payload, response)
	}
	if role == "merge_integration" {
		return validateIntegrationMerge(payload, response)
	}
	if role == "review_integration" {
		return validateIntegrationReview(payload, response)
	}
	if role == "integrate_answers" {
		return validateAnswerIntegration(payload, response)
	}
	if role == "curate_guide" {
		return validateGuideSelection(payload, response)
	}
	if role == "consolidate_subjects" {
		catalog := index(items(payload["consolidation_catalog"]))
		seen, identities := map[string]bool{}, map[string]bool{}
		for _, group := range items(response["groups"]) {
			title, scope := strings.TrimSpace(textValue(group["title"])), textValue(group["scope"])
			members := stringsValue(group["members"])
			if title == "" || scope == "" || len(members) == 0 || len(stringsValue(group["folder"])) > 2 {
				return errors.New("knowledge consolidation requires a titled scoped group with members and at most two folder levels")
			}
			key := identity([]any{"subject", strings.ToLower(scope), strings.ToLower(title)})
			if identities[key] {
				return errors.New("knowledge consolidation returned duplicate canonical headings")
			}
			identities[key] = true
			for _, id := range members {
				member := catalog[id]
				if member == nil || seen[id] {
					return errors.New("knowledge consolidation must assign each inspected draft exactly once")
				}
				if textValue(member["scope"]) != scope {
					return errors.New("knowledge consolidation cannot merge distinct scopes")
				}
				seen[id] = true
			}
		}
		if len(seen) != len(catalog) {
			return errors.New("knowledge consolidation must preserve the complete draft catalog")
		}
		return nil
	}
	if role != "discover" && role != "organize_subjects" {
		return nil
	}
	existing, notes := index(items(payload["existing_subjects"])), index(items(payload["catalog"]))
	for _, subject := range items(response["subjects"]) {
		target := textValue(subject["existing_subject_id"])
		if target != "" && existing[target] == nil {
			return errors.New("knowledge organization referenced an uninspected existing page")
		}
		if flag(payload["reuse_only"]) && target == "" {
			return errors.New("knowledge reuse-only organization proposed a new page")
		}
		for _, id := range stringsValue(subject["notes"]) {
			if notes[id] == nil {
				return errors.New("knowledge organization referenced an uninspected evidence note")
			}
		}
	}
	if role == "organize_subjects" {
		before, after := []string{}, []string{}
		for _, subject := range items(payload["proposed_subjects"]) {
			before = append(before, stringsValue(subject["notes"])...)
		}
		for _, subject := range items(response["subjects"]) {
			after = append(after, stringsValue(subject["notes"])...)
		}
		for _, id := range sortedUnique(before) {
			if !contains(after, id) {
				return fmt.Errorf("knowledge organization review must preserve planned evidence coverage (planned=%d reviewed=%d)", len(sortedUnique(before)), len(sortedUnique(after)))
			}
		}
	}
	return nil
}
