package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/session"
	"math"
	"os"
	"strings"
	"time"
	"unicode"
)

func (b *appBackend) library() *knowledge.Vault {
	return knowledge.Open(config.ProfilePath(b.profileDir, ""))
}
func libraryError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, knowledge.ErrPageChanged):
		return appwire.Errorf(appwire.CodeConflict, "Changed while you were editing. Your text is kept; reopen the page to review.")
	case errors.Is(err, knowledge.ErrInvalidTitle), errors.Is(err, knowledge.ErrInvalidLibraryChange):
		return appwire.Errorf(appwire.CodeBadParams, "%s", err)
	case errors.Is(err, os.ErrNotExist):
		return appwire.Errorf(appwire.CodeNotFound, "This page left your Library")
	case errors.Is(err, knowledge.ErrDisabled):
		return appwire.Errorf(appwire.CodeConflict, "Build your Library first")
	default:
		return appwire.Errorf(appwire.CodeEngine, "Could not read or update your Library. Try again.")
	}
}

// SaysKnowledgeNextRun advertises the optional timer in knowledge.snapshot.
func (*appBackend) SaysKnowledgeNextRun() bool { return true }

func (b *appBackend) KnowledgeSnapshot() (appwire.KnowledgeSnapshot, error) {
	b.watchLibrary()
	s, err := b.library().Snapshot()
	if err != nil {
		return appwire.KnowledgeSnapshot{}, libraryError(err)
	}
	r := appwire.KnowledgeSnapshot{CanRename: true, Collections: s.Collections, Revision: s.Revision, Enabled: s.Enabled, Pending: s.Pending, Model: s.Model, ModelEffort: config.KnowledgeEffortAt(b.profileDir), Pages: []appwire.KnowledgeHead{}, Build: appwire.KnowledgeBuild{NextRunAt: s.Build.NextRunAt, FinishedAt: s.Build.FinishedAt, Phase: s.Build.Phase, Chats: s.Build.Chats, Imported: s.Build.Imported, Sources: s.Build.Sources, Problems: s.Build.Problems, CapUSD: s.Build.CapUSD, CapSpentUSD: s.Build.CapSpentUSD, Error: s.Build.Error}}
	if excluded, err := b.library().Excluded(); err == nil {
		r.ExcludedChats = excluded
	}
	r.HoldLearned = s.HoldLearned
	if !s.Enabled {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		journals, e := session.KnowledgeHistory(session.PlacesRoot(), config.ProfilePath(b.profileDir, "")).Inventory(ctx)
		cancel()
		if e == nil {
			n, jobs := 0, 0
			for _, j := range journals {
				if !j.Job {
					n++
				} else {
					jobs++
				}
			}
			r.SavedChats = &n
			r.Inputs = appKnowledgeInputs(n, jobs, s.Build.Imported)
		}
	}
	for _, p := range s.Pages {
		h := appwire.KnowledgeHead{Review: p.Review, ReviewPending: p.ReviewPending, Collection: p.Collection, Draft: p.Draft, Held: p.Held, ID: p.ID, Title: p.Title, TitleEdited: p.TitleEdited, Folder: append([]string{}, p.Folder...), Kind: p.Kind, Revision: p.Revision, HumanEdited: p.HumanEdited, NeedsEditorialUpdate: p.NeedsEditorialUpdate, FromChats: knowledge.LearnedFromChats(p), Sections: []string{}, LearnedAt: knowledge.LearnedAt(p)}
		linked := map[string]bool{}
		for _, l := range p.Links {
			if l.ID != p.ID {
				linked[l.ID] = true
			}
		}
		h.Links = len(linked)
		if h.LearnedAt == "" {
			h.LearnedAt = p.LearnedAt
		}
		for _, e := range p.Evidence {
			if at, err := time.Parse(time.RFC3339Nano, e.TS); err == nil {
				previous, _ := time.Parse(time.RFC3339Nano, h.UpdatedAt)
				if at.After(previous) {
					h.UpdatedAt = e.TS
				}
			}
		}
		if p.HumanEditedAt != "" {
			at, _ := time.Parse(time.RFC3339Nano, p.HumanEditedAt)
			previous, _ := time.Parse(time.RFC3339Nano, h.UpdatedAt)
			if at.After(previous) {
				h.UpdatedAt = p.HumanEditedAt
			}
		}
		for _, section := range p.Sections {
			if h.Summary == "" && len(section.Paragraphs) > 0 {
				text := []rune(section.Paragraphs[0].Text)
				const summaryLimit = 240
				if len(text) > summaryLimit {
					h.Summary = strings.TrimRightFunc(string(text[:summaryLimit-1]), unicode.IsSpace) + "…"
				} else {
					h.Summary = string(text)
				}
			}
			h.Sections = append(h.Sections, section.Heading)
		}
		for _, c := range p.Conflicts {
			if c.State == "unresolved" {
				h.HasConflict = true
			}
		}
		r.Pages = append(r.Pages, h)
	}
	return r, nil
}
func (b *appBackend) KnowledgeRead(id string) (knowledge.PageDetail, error) {
	p, e := b.library().ReadDetail(id)
	if e == nil {
		if p.Folder == nil {
			p.Folder = []string{}
		}
		if p.Sections == nil {
			p.Sections = []knowledge.Section{}
		}
		for i := range p.Sections {
			if p.Sections[i].Paragraphs == nil {
				p.Sections[i].Paragraphs = []knowledge.Paragraph{}
			}
		}
		// Each source chat by its title, when this app holds the chat.
		b.locked(func() {
			for key, loc := range p.Sources {
				if a := b.agents[loc.Session]; a != nil && loc.Session != "" {
					loc.Title = strings.TrimSpace(a.view.Title)
					p.Sources[key] = loc
				}
			}
		})
	}
	return p, libraryError(e)
}
func (b *appBackend) KnowledgeSearch(q string, limit int) ([]appwire.KnowledgeSearchHit, error) {
	hits, e := b.library().Search(q, limit)
	r := []appwire.KnowledgeSearchHit{}
	for _, h := range hits {
		r = append(r, appwire.KnowledgeSearchHit{ID: h.Page.ID, Title: h.Page.Title, Folder: append([]string{}, h.Page.Folder...), Snippet: h.Snippet})
	}
	return r, libraryError(e)
}
func (b *appBackend) KnowledgeSearchFiles(q string, limit int) ([]appwire.KnowledgeSearchHit, error) {
	hits, err := b.library().SearchFileSources(q, limit)
	result := []appwire.KnowledgeSearchHit{}
	for _, hit := range hits {
		file, ok := workstreamFileSource(hit.ID)
		if !ok {
			continue
		}
		file.Name = hit.Name
		title := file.Name
		if title == "" {
			title = file.ID
		}
		result = append(result, appwire.KnowledgeSearchHit{ID: hit.ID, Title: title, Folder: []string{}, Snippet: hit.Snippet, File: &file})
	}
	return result, libraryError(err)
}

func (b *appBackend) libraryChanged() {
	b.syncLibraryInbox()
	if b.emit == nil {
		return
	}
	s, e := b.library().Status()
	if e == nil {
		b.emit.Emit(appwire.EventKnowledgeChanged, appwire.KnowledgeRevision{Revision: s.Revision})
	}
}
func (b *appBackend) KnowledgeEdit(p appwire.KnowledgeMutation) (appwire.KnowledgeRevision, error) {
	page, err := b.library().SavePage(p.ID, p.Revision, p.Markdown)
	if err != nil {
		return appwire.KnowledgeRevision{}, libraryError(err)
	}
	b.libraryChanged()
	return appwire.KnowledgeRevision{Revision: page.Revision}, nil
}
func (b *appBackend) KnowledgeRename(p appwire.KnowledgeRename) (appwire.KnowledgeRevision, error) {
	v := b.library()
	if err := v.RenamePage(p.ID, p.Revision, p.Title); err != nil {
		return appwire.KnowledgeRevision{}, libraryError(err)
	}
	page, err := v.Read(p.ID)
	b.libraryChanged()
	return appwire.KnowledgeRevision{Revision: page.Revision}, libraryError(err)
}
func (b *appBackend) KnowledgeDelete(p appwire.KnowledgeMutation) error {
	if e := b.library().DeletePage(p.ID, p.Revision); e != nil {
		return libraryError(e)
	}
	b.libraryChanged()
	return nil
}

// knowledgeCanBuild refuses a Build the worker could only fail, naming what
// is missing, so pressing it is answered instead of failing again unseen.
func (b *appBackend) knowledgeCanBuild() error {
	proc, e := b.process()
	if e != nil {
		return libraryError(e)
	}
	// The settings as they are now, read under the process lock: a provider
	// connected a moment ago counts, as it does for the worker's next pass.
	if knowledgeKey(proc.launchSettings()) == "" {
		return appwire.Errorf(appwire.CodeModelUnavailable, "%s", knowledge.NeedsOpenRouterNotice)
	}
	return nil
}

func (b *appBackend) KnowledgeBuild() error {
	if e := b.knowledgeCanBuild(); e != nil {
		return e
	}
	if e := b.library().StartBuild(); e != nil {
		return libraryError(e)
	}
	b.libraryChanged()
	return nil
}

func (b *appBackend) KnowledgeSettle(p appwire.KnowledgeSettlement) (appwire.KnowledgeRevision, error) {
	keep := p.KeepClaims
	if p.Keep != "" {
		keep = []string{p.Keep}
	}
	page, err := b.library().SettlePageClaims(p.ID, p.Revision, p.Conflict, keep, p.Note)
	if err != nil {
		return appwire.KnowledgeRevision{}, libraryError(err)
	}
	b.libraryChanged()
	return appwire.KnowledgeRevision{Revision: page.Revision}, nil
}
func (b *appBackend) KnowledgeSource(id, source string) (appwire.KnowledgeLocation, error) {
	page, err := b.library().ReadDetail(id)
	if err != nil {
		return appwire.KnowledgeLocation{}, libraryError(err)
	}
	if file, ok := workstreamFileSource(source); ok {
		if _, cited := page.Sources[source]; !cited {
			return appwire.KnowledgeLocation{}, appwire.Errorf(appwire.CodeNotFound, "This source file is unavailable")
		}
		return appwire.KnowledgeLocation{File: &file}, nil
	}
	location, ok := page.Sources[source]
	if !ok || location.Session == "" {
		return appwire.KnowledgeLocation{}, appwire.Errorf(appwire.CodeNotFound, "This source chat is unavailable")
	}
	var quote string
	for _, e := range page.Evidence {
		if e.Source == source {
			quote = e.Quote
			break
		}
	}
	if quote == "" {
		for _, c := range page.ClaimDetails {
			for _, e := range c.Evidence {
				if e.Source == source {
					quote = e.Quote
					break
				}
			}
		}
	}
	before := ""
	for n := 0; n < 10; n++ {
		entries, more, err := b.Entries(location.Session, before, 500)
		if err != nil {
			return appwire.KnowledgeLocation{}, appwire.Errorf(appwire.CodeNotFound, "Chat deleted or unavailable")
		}
		for _, entry := range entries {
			if quote != "" && strings.Contains(entry.Text, quote) && (entry.Kind == appwire.EntryUser || entry.Kind == appwire.EntryAnswer) {
				if stamp, e := time.Parse(time.RFC3339Nano, location.TS); e == nil && !entry.At.Equal(stamp) {
					continue
				}
				return appwire.KnowledgeLocation{Chat: location.Session, Message: entry.ID}, nil
			}
		}
		if !more || len(entries) == 0 {
			break
		}
		before = entries[0].ID
	}
	return appwire.KnowledgeLocation{}, appwire.Errorf(appwire.CodeNotFound, "The source message is unavailable")
}

// The compiler belongs to the process and may publish without a desk command.
// Sampling its small status row keeps every window informed without re-reading
// article bodies or starting another compiler worker.
func (b *appBackend) watchLibrary() {
	if b.emit == nil || b.left == nil {
		return
	}
	b.libraryWatch.Do(func() {
		guard.Go("app/library", func() {
			tick := time.NewTicker(2 * time.Second)
			defer tick.Stop()
			last := ""
			lastRevision := ""
			for {
				select {
				case <-b.left:
					return
				case <-tick.C:
					s, err := b.library().Status()
					if err != nil {
						continue
					}
					fingerprint := fmt.Sprintf("%s:%s:%d:%d:%d:%d:%t:%s", s.Revision, s.Build.Phase, s.Build.Imported, s.Build.Sources, s.Build.Problems, s.Pending, s.Enabled, s.Model)
					if s.Revision != lastRevision {
						lastRevision = s.Revision
						b.syncLibraryInbox()
					}
					if fingerprint != last {
						last = fingerprint
						b.emit.Emit(appwire.EventKnowledgeChanged, appwire.KnowledgeRevision{Revision: s.Revision})
					}
				}
			}
		})
	})
}

// KnowledgeCapture keeps what a person chose to add: a workstream file (Add to
// Library) or a passage of a saved reply (Keep in Library). A DELIBERATE ADD
// NEVER WAITS ON LEARNING (owner decision 5, knowledge/keep.go): with "Learn
// from chats and jobs" off, the words are still kept and written into the
// Library, and nothing else is read.
func (b *appBackend) KnowledgeCapture(p appwire.KnowledgeCapture) error {
	if p.File != nil && p.Upload != nil {
		return appwire.Errorf(appwire.CodeBadParams, "Add one file at a time")
	}
	if p.File != nil {
		return b.captureWorkstreamFile(*p.File, p.Text)
	}
	if p.Upload != nil {
		source, err := uploadSource(*p.Upload, p.Text, b.now())
		if err != nil {
			return err
		}
		return b.keepInLibrary(source)
	}
	before := ""
	for n := 0; n < 10; n++ {
		entries, more, err := b.Entries(p.Chat, before, 500)
		if err != nil {
			return appwire.Errorf(appwire.CodeNotFound, "This chat is unavailable")
		}
		for _, entry := range entries {
			if entry.ID == p.Message {
				if entry.Kind != appwire.EntryAnswer || !strings.Contains(entry.Text, p.Text) {
					return appwire.Errorf(appwire.CodeBadParams, "Choose words from a saved agent reply")
				}
				sum := sha256.Sum256([]byte(p.Chat + "\x00" + p.Message + "\x00" + p.Text))
				source := knowledge.Source{ID: fmt.Sprintf("%s%x", knowledge.KeptPassagePrefix, sum), Session: p.Chat, Text: p.Text, TS: entry.At.UTC().Format(time.RFC3339Nano), Role: "assistant", Kind: "agent_synthesis"}
				var transcript, title string
				b.locked(func() {
					if agent := b.agents[p.Chat]; agent != nil && agent.hosted == nil && agent.liveRemote == nil {
						transcript, title = agent.transcript, agent.view.Title
					}
				})
				if transcript != "" {
					project := session.WorkstreamAt(session.DirOf(transcript))
					if project != "" && !strings.ContainsAny(project, ":/") {
						if err := b.library().KeepProjectPassage(source, project, title); err != nil {
							return libraryError(err)
						}
						b.libraryChanged()
						return nil
					}
				}
				return b.keepInLibrary(source)
			}
		}
		if !more || len(entries) == 0 {
			break
		}
		before = entries[0].ID
	}
	return appwire.Errorf(appwire.CodeNotFound, "The saved reply is unavailable")
}

// A kept workstream file's source id is "workstream-file:<address>/<file>@<hash>"
// (a long file's spans add ":span:<n>" after the hash). The address may itself
// hold a slash (org:<connection>/<id>), and a file id never does, so the last
// slash before the hash is the one between them. The hash is of the words, so
// keeping the same file twice is one source, and keeping it after an edit is a
// new one beside the old.
const workstreamFileSourcePrefix = knowledge.WorkstreamFileSourcePrefix

func (b *appBackend) captureWorkstreamFile(file appwire.KnowledgeFile, text string) error {
	if strings.ContainsAny(file.ID, "/@") {
		return appwire.Errorf(appwire.CodeBadParams, "Choose a file in a workstream")
	}
	at := time.Now()
	if b.now != nil {
		at = b.now()
	}
	words := text
	if name := strings.TrimSpace(file.Name); name != "" {
		words = name + "\n\n" + text
	}
	sum := sha256.Sum256([]byte(words))
	source := knowledge.Source{
		ID:      fmt.Sprintf("%s%s/%s@%x", workstreamFileSourcePrefix, file.Workstream, file.ID, sum[:12]),
		Session: "workstream:" + file.Workstream,
		Text:    words,
		TS:      at.UTC().Format(time.RFC3339Nano),
		Role:    "user",
		Kind:    knowledge.KindWorkstreamFile,
		Name:    strings.TrimSpace(file.Name),
	}
	return b.keepInLibrary(source)
}

// keepInLibrary stores a person's deliberate add and sees it written into the
// Library. With learning on, the background build writes it as it writes
// everything; with learning off there is no background build, so this add is
// written on its own, scoped to its own words ([knowledge.Vault.Write]).
func (b *appBackend) keepInLibrary(source knowledge.Source) error {
	v := b.library()
	if err := v.Admit(source); err != nil {
		return libraryError(err)
	}
	if !v.Enabled() {
		writeKeptToLibrary(b, source.Session)
	}
	b.libraryChanged()
	return nil
}

// writeKeptToLibrary writes one deliberate add into the Library in the
// background, on the engine process's lifetime and the person's own key. A
// failure leaves the source pending, which the next add or a Build retries.
// Tests replace it to see that the write was asked for without a model.
var writeKeptToLibrary = func(b *appBackend, session string) {
	proc, err := b.process()
	if err != nil {
		return
	}
	guard.Go("app/library-keep", func() {
		ctx, cancel := context.WithTimeout(proc.lifetime(), 10*time.Minute)
		defer cancel()
		_ = b.library().Write(ctx, config.APIKeyAt(b.profileDir), session)
		b.libraryChanged()
	})
}

func workstreamFileSource(source string) (appwire.KnowledgeFile, bool) {
	rest, ok := strings.CutPrefix(source, workstreamFileSourcePrefix)
	if !ok {
		return appwire.KnowledgeFile{}, false
	}
	at := strings.LastIndex(rest, "@")
	if at < 0 {
		return appwire.KnowledgeFile{}, false
	}
	rest = rest[:at]
	slash := strings.LastIndex(rest, "/")
	if slash <= 0 || slash == len(rest)-1 {
		return appwire.KnowledgeFile{}, false
	}
	return appwire.KnowledgeFile{Workstream: rest[:slash], ID: rest[slash+1:]}, true
}

// appKnowledgeInputs is the eligible input count by source, in a fixed order.
func appKnowledgeInputs(chats, jobs, imported int) []appwire.KnowledgeInput {
	return []appwire.KnowledgeInput{{Source: "chat", Count: chats}, {Source: "job", Count: jobs}, {Source: "imported", Count: imported}}
}

// uploadSource is a file from the person's disk as a Library source: its name
// and words, keyed by their hash, so adding the same file twice is one source.
func uploadSource(up appwire.KnowledgeUpload, text string, at time.Time) (knowledge.Source, error) {
	name := strings.TrimSpace(up.Name)
	if name == "" || len(name) > 255 || strings.ContainsAny(name, "/\\") || strings.TrimSpace(text) == "" {
		return knowledge.Source{}, appwire.Errorf(appwire.CodeBadParams, "Choose a file by its name, with its words")
	}
	words := name + "\n\n" + text
	sum := sha256.Sum256([]byte(words))
	return knowledge.Source{ID: fmt.Sprintf("%s%x", knowledge.UploadSourcePrefix, sum[:12]), Session: "upload:" + name, Text: words,
		TS: at.UTC().Format(time.RFC3339Nano), Role: "user", Kind: knowledge.KindUpload, Name: name}, nil
}

// KnowledgeExclude marks one chat as never read by learning, or reads it again.
func (b *appBackend) KnowledgeExclude(chat string, exclude bool) (appwire.KnowledgeExclusion, error) {
	out, err := b.library().SetExcluded(chat, exclude)
	if err != nil {
		return appwire.KnowledgeExclusion{}, libraryError(err)
	}
	b.libraryChanged()
	return appwire.KnowledgeExclusion{Excluded: out}, nil
}

// KnowledgeHold switches "Changes wait for review" for the Library.
func (b *appBackend) KnowledgeHold(on bool) (appwire.KnowledgeHold, error) {
	out, err := b.library().SetHoldLearned(on)
	if err != nil {
		return appwire.KnowledgeHold{}, libraryError(err)
	}
	b.libraryChanged()
	return appwire.KnowledgeHold{On: out}, nil
}

// KnowledgeBuildEstimate quotes a Personal Library build before any spend:
// the saved chats and jobs learning would read, less excluded chats, priced
// at the Library model's rates. It is an estimate; the cap is enforced.
func (b *appBackend) KnowledgeBuildEstimate() (appwire.KnowledgeBuildEstimate, error) {
	_, cc, rates, err := b.recallRoute()
	if err != nil {
		return appwire.KnowledgeBuildEstimate{}, err
	}
	excluded := map[string]bool{}
	if ids, err := b.library().Excluded(); err == nil {
		for _, id := range ids {
			excluded[id] = true
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	journals, err := session.KnowledgeHistory(session.PlacesRoot(), config.ProfilePath(b.profileDir, "")).Inventory(ctx)
	cancel()
	if err != nil {
		return appwire.KnowledgeBuildEstimate{}, libraryError(err)
	}
	out := appwire.KnowledgeBuildEstimate{Estimate: true, Model: cc.Model}
	for _, j := range journals {
		if excluded[j.Session] || excluded[j.ID] {
			continue
		}
		if j.Job {
			out.Jobs++
		} else {
			out.Chats++
		}
		out.InputBytes += max(j.Size, 0)
	}
	out.USD = knowledge.BuildEstimate(out.InputBytes, rates)
	out.SuggestedCapUSD = max(0.5, math.Ceil(out.USD*1.25*2)/2)
	return out, nil
}

// KnowledgeBuildCapped starts a build that stops at capUSD of new spend.
func (b *appBackend) KnowledgeBuildCapped(capUSD float64) error {
	if e := b.knowledgeCanBuild(); e != nil {
		return e
	}
	if e := b.library().StartBuildCapped(capUSD); e != nil {
		return libraryError(e)
	}
	b.libraryChanged()
	return nil
}

// KnowledgeSessionLessons lists what one chat taught across every page.
func (b *appBackend) KnowledgeSessionLessons(session string) ([]knowledge.SessionLesson, error) {
	out, err := b.library().SessionLessons(session)
	return out, libraryError(err)
}
