// Package knowledge owns opt-in, profile-wide knowledge capture and browsing.
// Capture is local and model-free. Flush runs the native compiler.
package knowledge

import (
	"context"
	"crypto/sha256"
	"time"

	"encoding/hex"
	"encoding/json"
	"errors"
	_ "modernc.org/sqlite"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/roles"

	"path/filepath"
)

// Model is what a profile that chose nothing compiles on: the conversation's
// own default, because the Library follows the model the person chose
// (config.KnowledgeModelAt) and a fresh profile has chosen the default.
const Model = config.DefaultModel

var ErrDisabled = errors.New("knowledge is not enabled for this profile")

type Source struct {
	Name    string `json:"name,omitempty"`
	Project string `json:"project,omitempty"`
	ID      string `json:"id"`
	Session string `json:"session"`
	Role    string `json:"role"`
	TS      string `json:"ts"`
	Text    string `json:"text"`
	Kind    string `json:"kind"`
	Job     bool   `json:"job,omitempty"`
}
type Link struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}
type InlineLink struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}
type Evidence struct {
	Source string `json:"source"`
	Quote  string `json:"quote"`
	TS     string `json:"ts,omitempty"`
	Role   string `json:"role,omitempty"`
}
type Paragraph struct {
	Derivation  string       `json:"derivation,omitempty"`
	Text        string       `json:"text"`
	Claims      []string     `json:"claims"`
	Evidence    []Evidence   `json:"evidence"`
	InlineLinks []InlineLink `json:"inline_links"`
}
type Section struct {
	Heading    string      `json:"heading"`
	Paragraphs []Paragraph `json:"paragraphs"`
}
type Conflict struct {
	ID     string   `json:"id,omitempty"`
	Claims []string `json:"claims"`
	Reason string   `json:"reason"`
	State  string   `json:"state"`
	// Sides is each account on a page read, in Claims order; never stored.
	Sides []ConflictSide `json:"sides,omitempty"`
	// AroseAt is when the disagreement began, on a page read: the moment the
	// later of its accounts was first said, from the claims' own evidence.
	// It is not when learning noticed it. Absent when an account has no
	// dated evidence. Hello feature knowledge.conflict_arose_at.
	AroseAt string `json:"arose_at,omitempty"`
}

// ConflictSide is one account of a disagreement: its claim, its words, and
// the words where it differs from the other account ("72 hours"), empty
// when that cannot be said in a few words.
type ConflictSide struct {
	Claim string `json:"claim"`
	Text  string `json:"text"`
	Value string `json:"value,omitempty"`
}
type Page struct {
	Review        *PageReview `json:"review,omitempty"`
	ReviewPending bool        `json:"review_pending,omitempty"`
	Collection    string      `json:"collection,omitempty"`
	Draft         bool        `json:"draft,omitempty"`
	// Held is a learned page waiting for the person's Accept while the
	// Library holds learned pages (SetHoldLearned): it is listed for review
	// but kept out of search, links and answers.
	Held                 bool         `json:"held,omitempty"`
	Resolutions          []Resolution `json:"resolutions,omitempty"`
	Conflicts            []Conflict   `json:"conflicts,omitempty"`
	OriginalEvidence     []Evidence   `json:"original_evidence,omitempty"`
	Revision             string       `json:"revision,omitempty"`
	HumanEditedAt        string       `json:"human_edited_at,omitempty"`
	HumanEdited          bool         `json:"human_edited,omitempty"`
	Markdown             string       `json:"manual_markdown,omitempty"`
	ID                   string       `json:"id"`
	Title                string       `json:"title"`
	TitleEdited          bool         `json:"title_edited,omitempty"`
	Scope                string       `json:"scope"`
	Kind                 string       `json:"kind"`
	Folder               []string     `json:"folder"`
	Sections             []Section    `json:"sections"`
	Links                []Link       `json:"links"`
	Backlinks            []Link       `json:"backlinks"`
	Aliases              []string     `json:"aliases"`
	Claims               []string     `json:"claims"`
	Evidence             []Evidence   `json:"evidence,omitempty"`
	NeedsEditorialUpdate bool         `json:"needs_editorial_update"`
	LearningState        string       `json:"learning_state"`
	// LearnedAt is when a publication last changed what learning wrote on
	// this page (UTC, fixed-width RFC 3339). Absent on pages no chat taught
	// and on pages not changed since this was first recorded. Hello
	// knowledge.learned_at.
	LearnedAt string `json:"learned_at,omitempty"`
}
type Snapshot struct {
	Collections []Collection
	Revision    string
	Build       BuildStatus
	Enabled     bool
	HoldLearned bool
	Pages       []Page
	Pending     int
	NeedsUpdate bool
	LastError   string
	CostUSD     float64
	Model       string
}
type Result struct {
	Page    Page
	Snippet string
}
type Vault struct {
	root, profile string
	calls         func(context.Context) (context.Context, error)
	repeats       *compilerRepeats
	// chosen is the model the person (or organization) is on, read for each
	// compilation; nil reads the profile's own choice.
	chosen func() string
	// pinned says chosen is a one-model pin: it wins over the knowledge row.
	pinned bool
	// passSeen is what the last build pass found, written and read only by
	// the one goroutine running [Vault.Run], which backs off while it is the
	// same from pass to pass.
	passSeen string
	// passQuietAt is when the first chat the last pass held back goes quiet
	// (build_idle.go); zero when it held none. Owned like passSeen.
	passQuietAt time.Time
}

func hash(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }
func Open(profile string) *Vault {
	return &Vault{root: filepath.Join(profile, "knowledge"), profile: profile, repeats: &compilerRepeats{failed: make(map[string]compilerRepeat)}}
}
func (v *Vault) Directory() string { return v.root }

// WithChosenModel tells the vault which model the person is on, for a vault
// that runs beside a conversation whose model the profile does not record — an
// organization's job session answers on the organization's model.
func (v *Vault) WithChosenModel(chosen func() string) *Vault {
	v.chosen = chosen
	return v
}

// WithPinnedModel tells the vault the one model its session is pinned to.
// ONE MODEL MEANS ONE MODEL: the pin wins over the knowledge row a person
// saved, so a pinned session's Library calls no second model.
func (v *Vault) WithPinnedModel(pin func() string) *Vault {
	v.chosen, v.pinned = pin, true
	return v
}

// model is the one model this vault's compilations run on: the pin when it
// has one, else [config.KnowledgeModelAt].
func (v *Vault) model() string {
	chosen := ""
	if v.chosen != nil {
		chosen = v.chosen()
	}
	if pin, _ := roles.SplitEffort(chosen); v.pinned && pin != "" {
		return pin
	}
	return config.KnowledgeModelAt(v.profile, chosen)
}
func materializePages(vault document) ([]Page, error) {
	b, err := json.Marshal(vault)
	if err != nil {
		return nil, err
	}
	var pages []Page
	var data struct {
		Notes  []Page `json:"notes"`
		Claims []struct {
			ID       string     `json:"id"`
			Text     string     `json:"text"`
			Kind     string     `json:"kind"`
			Status   string     `json:"status"`
			Evidence []Evidence `json:"evidence"`
		} `json:"claims"`
		Sources map[string]struct {
			Role string `json:"role"`
			TS   string `json:"ts"`
		} `json:"sources"`
	}
	if e := json.Unmarshal(b, &data); e != nil {
		return nil, e
	}
	pages = data.Notes
	claimIndex := make(map[string]int, len(data.Claims))
	for i, c := range data.Claims {
		claimIndex[c.ID] = i
	}
	for i := range pages {
		p := &pages[i]
		seen := map[string]bool{}
		add := func(e Evidence) {
			key := e.Source + "\x00" + e.Quote
			if seen[key] {
				return
			}
			seen[key] = true
			if src, ok := data.Sources[e.Source]; ok {
				e.Role = src.Role
				e.TS = src.TS
			}
			p.Evidence = append(p.Evidence, e)
		}
		for _, e := range p.OriginalEvidence {
			add(e)
		}
		for si := range p.Sections {
			for pi := range p.Sections[si].Paragraphs {
				para := &p.Sections[si].Paragraphs[pi]
				cited := map[string]bool{}
				var evidence []Evidence
				cite := func(e Evidence) {
					key := e.Source + "\x00" + e.Quote
					if cited[key] {
						return
					}
					cited[key] = true
					if source, ok := data.Sources[e.Source]; ok {
						e.Role = source.Role
						e.TS = source.TS
					}
					evidence = append(evidence, e)
					add(e)
				}
				for _, e := range para.Evidence {
					cite(e)
				}
				for _, id := range para.Claims {
					if index, ok := claimIndex[id]; ok && data.Claims[index].Status == "active" {
						for _, e := range data.Claims[index].Evidence {
							cite(e)
						}
					}
				}
				para.Evidence = evidence
			}
		}
		var paragraphs []Paragraph
		for _, id := range p.Claims {
			index, ok := claimIndex[id]
			if !ok {
				continue
			}
			c := data.Claims[index]
			if c.Status != "active" {
				continue
			}
			for _, e := range c.Evidence {
				add(e)
			}
			paragraphs = append(paragraphs, Paragraph{Text: "[" + c.Kind + "] " + c.Text, Claims: []string{c.ID}, Evidence: c.Evidence})
		}
		if p.Kind != "subject" && len(p.Sections) == 0 && len(paragraphs) > 0 {
			p.Sections = []Section{{Heading: "Recorded knowledge", Paragraphs: paragraphs}}
		}
	}

	return pages, nil
}
func (v *Vault) Flush(ctx context.Context, key string, force bool) error {
	return v.compile(ctx, key, force)
}
