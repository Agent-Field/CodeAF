package main

import (
	"encoding/json"
	"strings"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

const skillDraftPrompt = "Draft a reusable agent skill (a SKILL.md) from the user's material: a past chat and/or a brief. Return only JSON with string fields name (lowercase words joined by hyphens, at most 64 characters), description (one line saying when to use the skill, at most 300 characters) and markdown (the SKILL.md body: when to use it, the steps, and how to check the result). Do not include secrets, personal data, file paths from the chat, a model, or spending limits."
const skillDraftTokens = draftAnswerRoom

// skillDraftChatMost bounds the chat words sent: the latest turns, which
// carry the working method, within the quoted prompt.
const skillDraftChatMost = 24000

// SkillDraftEstimate prices a skill draft from one of the person's chats
// and/or a brief, before any model spend.
func (b *appBackend) SkillDraftEstimate(p appwire.SkillDraftRequest) (appwire.RoleBuildEstimate, error) {
	p.Chat, p.Brief, p.Model = strings.TrimSpace(p.Chat), strings.TrimSpace(p.Brief), strings.TrimSpace(p.Model)
	if (p.Chat == "" && p.Brief == "") || len(p.Brief) > 8000 || len(p.Chat) > 256 || len(p.Model) > 512 {
		return appwire.RoleBuildEstimate{}, appwire.Errorf(appwire.CodeBadParams, "choose a chat or describe the skill in up to 8000 bytes")
	}
	var material strings.Builder
	if p.Brief != "" {
		material.WriteString("Brief:\n" + p.Brief + "\n\n")
	}
	if p.Chat != "" {
		words, err := b.skillDraftChatWords(p.Chat)
		if err != nil {
			return appwire.RoleBuildEstimate{}, err
		}
		material.WriteString("Chat:\n" + words)
	}
	return b.quoteDraft(roleBuildQuote{brief: material.String(), prompt: skillDraftPrompt, tokens: skillDraftTokens, kind: "skill"}, p.Model, "the skill draft")
}

// skillDraftChatWords is the person's and the agent's words in one of the
// person's own chats, newest kept when it is long. Tool output stays out.
func (b *appBackend) skillDraftChatWords(chat string) (string, error) {
	entries, _, err := b.Entries(chat, "", 400)
	if err != nil {
		return "", err
	}
	lines := []string{}
	for _, e := range entries {
		text := strings.TrimSpace(e.Text)
		if text == "" {
			continue
		}
		switch e.Kind {
		case "user", "steer":
			lines = append(lines, "Person: "+text)
		case "answer":
			lines = append(lines, "Agent: "+text)
		}
	}
	if len(lines) == 0 {
		return "", appwire.Errorf(appwire.CodeBadParams, "that chat has no words to draft a skill from")
	}
	words := strings.Join(lines, "\n\n")
	if len(words) > skillDraftChatMost {
		words = words[len(words)-skillDraftChatMost:]
		if i := strings.IndexByte(words, '\n'); i >= 0 {
			words = words[i+1:]
		}
	}
	return strings.ToValidUTF8(words, ""), nil
}

// SkillDraft spends an approved skill-draft estimate on its one request and
// returns the unsaved draft; skills.create saves it.
func (b *appBackend) SkillDraft(p appwire.RoleBuildApproval) (appwire.SkillDraftResult, error) {
	if !p.Approve || p.Estimate == "" {
		return appwire.SkillDraftResult{}, appwire.Errorf(appwire.CodeBadParams, "approve a skill draft estimate first")
	}
	if err := b.pairingWorkRefusal(); err != nil {
		return appwire.SkillDraftResult{}, err
	}
	if b.isClosing() {
		return appwire.SkillDraftResult{}, appwire.Errorf(appwire.CodeClosed, "codeaf is shutting down")
	}
	response, model, usd, err := b.spendDraftQuote(p.Estimate, "skill", "skill draft")
	if err != nil {
		return appwire.SkillDraftResult{}, err
	}
	var draft appwire.SkillDraft
	raw := strings.TrimSpace(response.Text())
	raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(raw, "```json"), "```"))
	if json.Unmarshal([]byte(raw), &draft) != nil {
		return appwire.SkillDraftResult{}, appwire.Errorf(appwire.CodeEngine, "the model did not return a skill draft")
	}
	draft.Name = skillDraftName(draft.Name)
	draft.Description = strings.Join(strings.Fields(draft.Description), " ")
	draft.Markdown = strings.TrimSpace(draft.Markdown)
	if draft.Name == "" || draft.Description == "" || draft.Markdown == "" {
		return appwire.SkillDraftResult{}, appwire.Errorf(appwire.CodeEngine, "the model did not return a complete skill draft")
	}
	out := appwire.SkillDraftResult{Draft: draft, Model: model, ServedModel: strings.TrimSpace(response.Model), Usage: appwire.ErrandUsage{CostUSD: usd}}
	if response.Usage != nil {
		out.Usage.In, out.Usage.Out = response.Usage.PromptTokens, response.Usage.CompletionTokens
	}
	return out, nil
}

// skillDraftName folds a drafted name into a skill name: lowercase letters
// and digits joined by single hyphens, at most 64 characters.
func skillDraftName(name string) string {
	var out strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out.WriteRune(r)
			dash = false
			continue
		}
		if (unicode.IsSpace(r) || r == '-' || r == '_') && out.Len() > 0 && !dash {
			out.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(out.String(), "-")
	if len(s) > 64 {
		s = strings.Trim(s[:64], "-")
	}
	return s
}
