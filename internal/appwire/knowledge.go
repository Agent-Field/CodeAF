package appwire

import (
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"strings"
	"time"
)

const FeatureKnowledge = "knowledge"
const EventKnowledgeChanged = "knowledge.changed"

// FeatureKnowledgeModelEffort is announced by an engine whose knowledge row
// takes `model:effort`, whose snapshot carries model_effort, and whose
// Library recall asks for that effort.
const FeatureKnowledgeModelEffort = "knowledge.model_effort"

type KnowledgeHead struct {
	Review        *knowledge.PageReview `json:"review,omitempty"`
	ReviewPending bool                  `json:"review_pending,omitempty"`
	Collection    string                `json:"collection,omitempty"`
	Draft         bool                  `json:"draft,omitempty"`
	// Held is a learned page waiting for Accept while the Library holds
	// learned pages: listed here, absent from search and answers. Hello
	// feature knowledge.hold_learned.
	Held                 bool     `json:"held,omitempty"`
	Summary              string   `json:"summary,omitempty"`
	UpdatedAt            string   `json:"updated_at,omitempty"`
	ID                   string   `json:"id"`
	Title                string   `json:"title"`
	TitleEdited          bool     `json:"title_edited,omitempty"`
	Folder               []string `json:"folder"`
	Kind                 string   `json:"kind"`
	Revision             string   `json:"revision"`
	HumanEdited          bool     `json:"human_edited"`
	NeedsEditorialUpdate bool     `json:"needs_editorial_update"`
	HasConflict          bool     `json:"has_conflict"`
	// Links is how many other pages this one links to, each once.
	Links int `json:"links"`
	// FromChats is set when learning from chats wrote some of this page, not
	// only what a person added on purpose. The Library marks it "From your
	// chats", and a person can remove it.
	FromChats bool     `json:"from_chats,omitempty"`
	Sections  []string `json:"sections"`
	// LearnedAt is the newest moment a chat said something this page was
	// learned from (hello knowledge.learned_at), for "learned 40m ago" on a
	// pending change; absent when nothing was learned into it.
	LearnedAt string `json:"learned_at,omitempty"`
}
type KnowledgeBuild struct {
	// NextRunAt is the current worker timer, when learning is enabled.
	NextRunAt *time.Time `json:"next_run_at,omitempty"`
	// FinishedAt is when the last build ended; absent before one recorded it
	// (hello "knowledge.build_finished_at").
	FinishedAt *time.Time           `json:"finished_at,omitempty"`
	Phase      knowledge.BuildPhase `json:"phase"`
	Chats      int                  `json:"chats"`
	Imported   int                  `json:"imported"`
	Sources    int                  `json:"sources"`
	Problems   int                  `json:"problems"`
	// CapUSD is the cap the person set on this build and CapSpentUSD what it
	// has spent against it; absent without a cap. Hello feature
	// knowledge.build_estimate.
	CapUSD      *float64 `json:"cap_usd,omitempty"`
	CapSpentUSD *float64 `json:"cap_spent_usd,omitempty"`
	// Error is why the last build stopped, in words for the person; absent
	// when it did not.
	Error string `json:"error,omitempty"`
}

// KnowledgeInput is one source's eligible input count.
type KnowledgeInput struct {
	Source string `json:"source" enum:"chat,job,imported"`
	Count  int    `json:"count"`
}

type KnowledgeSnapshot struct {
	Collections []knowledge.Collection `json:"collections,omitempty"`
	CanRename   bool                   `json:"can_rename"`
	SavedChats  *int                   `json:"saved_chats,omitempty"`
	// Inputs is what learning would read if it were turned on, by source:
	// "chat" (saved chats), "job" (Factory job and task journals) and
	// "imported" (files and passages kept on purpose). Sent with saved_chats,
	// while learning is off. Hello feature knowledge.inputs_by_source.
	Inputs []KnowledgeInput `json:"inputs,omitempty"`
	// ExcludedChats are the chats the person told learning never to read
	// (knowledge.exclude). Hello feature knowledge.exclusions.
	ExcludedChats []string `json:"excluded_chats,omitempty"`
	// HoldLearned is "Changes wait for review": newly learned pages wait for
	// Accept before they appear (knowledge.hold). Hello feature
	// knowledge.hold_learned.
	HoldLearned bool           `json:"hold_learned"`
	Revision    string         `json:"revision"`
	Enabled     bool           `json:"enabled"`
	Build       KnowledgeBuild `json:"build"`
	Pending     int            `json:"pending"`
	Model       string         `json:"model"`
	// ModelEffort is the Library recall's effort (low, medium, high) from the
	// knowledge row's `:effort` suffix, absent when it names none. Hello
	// knowledge.model_effort.
	ModelEffort string          `json:"model_effort,omitempty"`
	Pages       []KnowledgeHead `json:"pages"`
}
type KnowledgeRevision struct {
	Revision string `json:"revision"`
	// Accepted answers a knowledge.edit that asked for accept: the edited
	// revision was accepted in the same call. Hello feature
	// knowledge.edit_accept.
	Accepted bool `json:"accepted,omitempty"`
}

// KnowledgeCapture keeps words in the Library. Its first form is a passage
// from a saved agent reply (chat, message, text). Its second form is a
// workstream file the person chose to keep (file, text) and names no chat: the
// desk sends the file's own words, and the engine records which file they came
// from so the Library can lead back to it.
type KnowledgeCapture struct {
	Chat    string         `json:"chat,omitempty"`
	Message string         `json:"message,omitempty"`
	Text    string         `json:"text"`
	File    *KnowledgeFile `json:"file,omitempty"`
	// Upload is the third form: a file the person chose from their own disk,
	// by its name, with its words in Text. The engine keeps the name and the
	// words, never a path. Hello feature knowledge.capture_upload.
	Upload *KnowledgeUpload `json:"upload,omitempty"`
}

// KnowledgeUpload names a file added from disk.
type KnowledgeUpload struct {
	Name string `json:"name"`
}

// FeatureKnowledgeCaptureUpload names an engine whose knowledge.capture
// takes the upload form.
const FeatureKnowledgeCaptureUpload = "knowledge.capture_upload"

// FeatureKnowledgeConflictAroseAt names an engine whose page reads give each
// conflict arose_at.
const FeatureKnowledgeConflictAroseAt = "knowledge.conflict_arose_at"

// FeatureKnowledgeMapEditedAt names an engine whose snapshot collections
// carry map_edited_at.
const FeatureKnowledgeMapEditedAt = "knowledge.map_edited_at"

// KnowledgeFile names a workstream file: the desk's workstream address (a
// Personal id, or org:<connection>/<id>), the file's id and its name.
type KnowledgeFile struct {
	Workstream string `json:"workstream"`
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
}

// FeatureKnowledgeCaptureFile is announced with the Library by an engine whose
// knowledge.capture takes the file form. A desk that does not see it leaves
// "Add to Library" off a file's menus, because an older engine would refuse
// every call for want of a chat.
const FeatureKnowledgeCaptureFile = "knowledge.capture_file"

// FeatureKnowledgeKeepAlways is announced by an engine whose knowledge.capture
// keeps a person's deliberate add (a file or a passage) with "Learn from chats
// and jobs" off, and writes it into the Library then (owner decision 5). A desk
// that does not see it offers Add to Library only while learning is on,
// because an older engine refuses the call otherwise.
const FeatureKnowledgeKeepAlways = "knowledge.keep_always"

// MaxKnowledgeCaptureFile bounds a kept file's words. A saved reply's passage is
// capped at 16000 characters; a file is a whole document, so it gets four times
// that, which the vault stores in spans.
const MaxKnowledgeCaptureFile = 64000

// KnowledgeLocation is where a Library source came from: a chat message, or,
// for a kept workstream file, the file (and then chat and message are empty).
type KnowledgeLocation struct {
	Chat    string         `json:"chat"`
	Message string         `json:"message"`
	File    *KnowledgeFile `json:"file,omitempty"`
}
type KnowledgeSettlement struct {
	KeepClaims []string `json:"keep_claims,omitempty"`
	ID         string   `json:"id"`
	Revision   string   `json:"revision"`
	Conflict   string   `json:"conflict"`
	Keep       string   `json:"keep"`
	Note       string   `json:"note"`
}
type KnowledgeMutation struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	Markdown string `json:"markdown"`
	// Accept, on knowledge.edit only, accepts the learned page AT THE
	// REVISION THE EDIT WROTE, so nothing that lands between the two is
	// accepted unseen. The edit is saved first; if the acceptance is refused
	// (the page changed again, or it holds an unresolved conflict) the call
	// fails and the edit stays.
	Accept bool `json:"accept,omitempty"`
}
type KnowledgeRename struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	Title    string `json:"title"`
}
type KnowledgeSearchHit struct {
	// File identifies the original file of a saved-source hit.
	File    *KnowledgeFile `json:"file,omitempty"`
	ID      string         `json:"id"`
	Title   string         `json:"title"`
	Folder  []string       `json:"folder"`
	Snippet string         `json:"snippet"`
}

// KnowledgeLibrary is the same profile vault the terminal reads, reached through
// explicit commands so an older engine never advertises an unusable Library.
type KnowledgeLibrary interface {
	KnowledgeSnapshot() (KnowledgeSnapshot, error)
	KnowledgeRead(string) (knowledge.PageDetail, error)
	KnowledgeSearch(string, int) ([]KnowledgeSearchHit, error)
	KnowledgeEdit(KnowledgeMutation) (KnowledgeRevision, error)
	KnowledgeRename(KnowledgeRename) (KnowledgeRevision, error)
	KnowledgeDelete(KnowledgeMutation) error
	KnowledgeBuild() error
	KnowledgeCapture(KnowledgeCapture) error
	KnowledgeSettle(KnowledgeSettlement) (KnowledgeRevision, error)
	KnowledgeSource(string, string) (KnowledgeLocation, error)
}

// FeatureKnowledgeSearchFiles advertises direct search of kept file sources.
const FeatureKnowledgeSearchFiles = "knowledge.search_files"

// FeatureKnowledgeNextRun advertises the optional compiler timer on snapshots.
const FeatureKnowledgeNextRun = "knowledge.next_run"

const FeatureKnowledgeLastConfirmed = "knowledge.last_confirmed_at"

// FeatureKnowledgeHeadsLinks advertises links on snapshot heads and
// build.finished_at.
const FeatureKnowledgeHeadsLinks = "knowledge.heads_links"

// FeatureKnowledgeLearnedAt advertises learned_at on snapshot heads.
const FeatureKnowledgeLearnedAt = "knowledge.learned_at"

// FeatureKnowledgeSourceTitles advertises sources[].title on knowledge.read.
const FeatureKnowledgeSourceTitles = "knowledge.source_titles"

type knowledgeFileSearch interface {
	KnowledgeSearchFiles(string, int) ([]KnowledgeSearchHit, error)
}

// FeatureKnowledgeBuildFinishedAt says knowledge.snapshot's build carries
// finished_at, when the last build ended.
const FeatureKnowledgeBuildFinishedAt = "knowledge.build_finished_at"

// FeatureKnowledgeEditAccept names an engine whose knowledge.edit takes
// accept.
const FeatureKnowledgeEditAccept = "knowledge.edit_accept"

// FeatureKnowledgeInputsBySource names an engine whose snapshot carries
// inputs while learning is off.
const FeatureKnowledgeInputsBySource = "knowledge.inputs_by_source"

func withKnowledgeFeature(h Hello, e Engine) Hello {
	if _, ok := e.(scopedKnowledgeRecall); ok {
		h = withFeature(h, FeatureKnowledgeRecallEstimate)
		h = withFeature(h, FeatureKnowledgeRecallRead)
		h = withFeature(h, FeatureKnowledgeRecallSpans)
		h = withFeature(h, FeatureKnowledgeRecallPagesRead)
		h = withFeature(h, FeatureKnowledgeLinkCounts)
		h = withFeature(h, FeatureKnowledgeAlsoFromChats)
		h = withFeature(h, FeatureKnowledgeAlsoFromChatsLessons)
		h = withFeature(h, FeatureKnowledgeRecallShortOf)
		h = withFeature(h, FeatureKnowledgeLearnedAt)
	}
	if _, ok := e.(knowledgeFileSearch); ok {
		h = withFeature(h, FeatureKnowledgeSearchFiles)
	}
	if state, ok := e.(interface{ SaysKnowledgeNextRun() bool }); ok && state.SaysKnowledgeNextRun() {
		h = withFeature(h, FeatureKnowledgeNextRun)
	}
	if _, ok := e.(KnowledgePersonal); ok {
		h = withFeature(h, FeatureKnowledgePersonal)
		if _, lib := e.(KnowledgeLibrary); lib {
			h = withFeature(h, FeatureKnowledgeEditAccept)
		}
	}
	if _, ok := e.(knowledgeSessionLessons); ok {
		h = withFeature(h, FeatureKnowledgeSessionLessons)
	}
	if _, ok := e.(KnowledgeLibrary); ok {
		h = withFeature(h, FeatureKnowledgeLastConfirmed)
		h = withFeature(h, FeatureKnowledgeBuildFinishedAt)
		h = withFeature(h, FeatureKnowledgeInputsBySource)
		h = withFeature(h, FeatureKnowledgeCaptureUpload)
		h = withFeature(h, FeatureKnowledgeConflictAroseAt)
		h = withFeature(h, FeatureKnowledgeMapEditedAt)
		if _, ok := e.(KnowledgeExcluder); ok {
			h = withFeature(h, FeatureKnowledgeExclusions)
		}
		if _, ok := e.(KnowledgeHolder); ok {
			h = withFeature(h, FeatureKnowledgeHoldLearned)
		}
		if _, ok := e.(KnowledgeBuildEstimator); ok {
			h = withFeature(h, FeatureKnowledgeBuildEstimate)
		}
		h = withFeature(h, FeatureKnowledgeHeadsLinks)
		h = withFeature(h, FeatureKnowledgeLearnedAt)
		h = withFeature(h, FeatureKnowledgeSourceTitles)
		return withFeature(withFeature(withFeature(h, FeatureKnowledge), FeatureKnowledgeCaptureFile), FeatureKnowledgeKeepAlways)
	}
	return h
}
func libraryCall[P, R any](call func(KnowledgeLibrary, P) (*R, error)) method {
	return typed(func(e Engine, p P) (*R, error) {
		lib, ok := e.(KnowledgeLibrary)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "This version of codeaf cannot show its Library")
		}
		return call(lib, p)
	})
}

type knowledgeSearchParams struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

func (p *knowledgeSearchParams) check() error {
	if len(p.Query) > 4096 {
		return Errorf(CodeBadParams, "Search is too long")
	}
	if p.Limit <= 0 || p.Limit > 100 {
		p.Limit = 30
	}
	return nil
}

func init() {
	methods[FeatureKnowledgeSearchFiles] = typed(func(e Engine, p knowledgeSearchParams) (*[]KnowledgeSearchHit, error) {
		door, ok := e.(knowledgeFileSearch)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "This version of codeaf cannot search saved file sources")
		}
		if err := p.check(); err != nil {
			return nil, err
		}
		hits, err := door.KnowledgeSearchFiles(p.Query, p.Limit)
		hits = nonNil(hits)
		return &hits, err
	})
	methods["knowledge.capture"] = libraryCall(func(l KnowledgeLibrary, p KnowledgeCapture) (*Empty, error) {
		if p.Upload != nil {
			if p.File != nil || p.Chat != "" || p.Message != "" || strings.TrimSpace(p.Upload.Name) == "" || len(p.Upload.Name) > 255 {
				return nil, Errorf(CodeBadParams, "Choose one file from your computer by its name")
			}
			if strings.TrimSpace(p.Text) == "" || len(p.Text) > MaxKnowledgeCaptureFile {
				return nil, Errorf(CodeBadParams, "Choose a file with words in it, under %d characters", MaxKnowledgeCaptureFile)
			}
			return done(l.KnowledgeCapture(p))
		}
		if p.File != nil {
			if p.Chat != "" || p.Message != "" || p.File.Workstream == "" || p.File.ID == "" || len(p.File.Workstream) > 256 || len(p.File.ID) > 256 || len(p.File.Name) > 512 {
				return nil, Errorf(CodeBadParams, "Choose a file in a workstream")
			}
			if strings.TrimSpace(p.Text) == "" || len(p.Text) > MaxKnowledgeCaptureFile {
				return nil, Errorf(CodeBadParams, "Choose a file with words in it, under %d characters", MaxKnowledgeCaptureFile)
			}
			return done(l.KnowledgeCapture(p))
		}
		if p.Chat == "" || p.Message == "" || strings.TrimSpace(p.Text) == "" || len(p.Text) > 16000 {
			return nil, Errorf(CodeBadParams, "Choose a passage under 16000 characters from a saved reply")
		}
		return done(l.KnowledgeCapture(p))
	})

	methods["knowledge.settle"] = libraryCall(func(l KnowledgeLibrary, p KnowledgeSettlement) (*KnowledgeRevision, error) {
		if p.ID == "" || p.Revision == "" || p.Conflict == "" || (p.Keep == "") == (len(p.KeepClaims) == 0) || len(p.Note) > 16000 {
			return nil, Errorf(CodeBadParams, "Choose an account in the current page revision")
		}
		r, e := l.KnowledgeSettle(p)
		return &r, e
	})
	methods["knowledge.source"] = libraryCall(func(l KnowledgeLibrary, p struct {
		ID     string `json:"id"`
		Source string `json:"source"`
	}) (*KnowledgeLocation, error) {
		if p.ID == "" || p.Source == "" {
			return nil, Errorf(CodeBadParams, "Choose a page source")
		}
		r, e := l.KnowledgeSource(p.ID, p.Source)
		return &r, e
	})

	methods["knowledge.snapshot"] = libraryCall(func(l KnowledgeLibrary, _ struct{}) (*KnowledgeSnapshot, error) {
		r, e := l.KnowledgeSnapshot()
		return &r, e
	})
	methods["knowledge.read"] = libraryCall(func(l KnowledgeLibrary, p IDParams) (*knowledge.PageDetail, error) {
		if e := needID("knowledge.read", p.ID); e != nil {
			return nil, e
		}
		r, e := l.KnowledgeRead(p.ID)
		return &r, e
	})
	methods["knowledge.search"] = libraryCall(func(l KnowledgeLibrary, p knowledgeSearchParams) (*[]KnowledgeSearchHit, error) {
		if err := p.check(); err != nil {
			return nil, err
		}
		r, e := l.KnowledgeSearch(p.Query, p.Limit)
		return &r, e
	})
	methods["knowledge.edit"] = libraryCall(func(l KnowledgeLibrary, p KnowledgeMutation) (*KnowledgeRevision, error) {
		if e := needID("knowledge.edit", p.ID); e != nil {
			return nil, e
		}
		if p.Revision == "" {
			return nil, Errorf(CodeBadParams, "A page revision is required")
		}
		if p.Accept {
			if _, ok := l.(KnowledgePersonal); !ok {
				return nil, Errorf(CodeUnknownMethod, "this engine cannot accept a Library page")
			}
		}
		r, e := l.KnowledgeEdit(p)
		if e != nil || !p.Accept {
			return &r, e
		}
		_, e = l.(KnowledgePersonal).KnowledgeReview(knowledge.ReviewRequest{Decision: knowledge.ReviewAccepted,
			Pages: []knowledge.ReviewTarget{{ID: p.ID, Revision: r.Revision}}})
		if e != nil {
			return nil, e
		}
		r.Accepted = true
		return &r, nil
	})
	methods["knowledge.rename"] = libraryCall(func(l KnowledgeLibrary, p KnowledgeRename) (*KnowledgeRevision, error) {
		if e := needID("knowledge.rename", p.ID); e != nil {
			return nil, e
		}
		if p.Revision == "" {
			return nil, Errorf(CodeBadParams, "A page revision is required")
		}
		r, e := l.KnowledgeRename(p)
		return &r, e
	})
	methods["knowledge.delete"] = libraryCall(func(l KnowledgeLibrary, p KnowledgeMutation) (*Empty, error) {
		if e := needID("knowledge.delete", p.ID); e != nil {
			return nil, e
		}
		if p.Revision == "" {
			return nil, Errorf(CodeBadParams, "A page revision is required")
		}
		return done(l.KnowledgeDelete(p))
	})
	// knowledge.build {cap_usd?}: with cap_usd (hello knowledge.build_estimate)
	// the build stops before it spends more than that from now.
	methods["knowledge.build"] = libraryCall(func(l KnowledgeLibrary, p struct {
		CapUSD float64 `json:"cap_usd,omitempty"`
	}) (*Empty, error) {
		if p.CapUSD == 0 {
			return done(l.KnowledgeBuild())
		}
		q, ok := l.(KnowledgeBuildEstimator)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot cap a Library build")
		}
		if p.CapUSD < 0.01 || p.CapUSD > 10000 {
			return nil, Errorf(CodeBadParams, "Choose a build cap from $0.01 to $10000")
		}
		return done(q.KnowledgeBuildCapped(p.CapUSD))
	})
}
