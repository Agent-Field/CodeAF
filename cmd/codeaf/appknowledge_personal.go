package main

import (
	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/knowledge"
)

func (b *appBackend) KnowledgeCollectionCreate(title string) (knowledge.Collection, error) {
	c, err := b.library().CreateCollection(title)
	if err == nil {
		b.libraryChanged()
	}
	return c, libraryError(err)
}

func (b *appBackend) KnowledgePageCreate(p knowledge.PageCreate) (appwire.KnowledgePageWrite, error) {
	page, err := b.library().CreatePage(p)
	return b.libraryPageWrite(page, err)
}

func (b *appBackend) KnowledgePagePublish(p appwire.KnowledgePageRevision) (appwire.KnowledgePageWrite, error) {
	page, err := b.library().PublishPage(p.ID, p.Revision)
	return b.libraryPageWrite(page, err)
}

func (b *appBackend) KnowledgePageMove(p knowledge.PageMove) (appwire.KnowledgePageWrite, error) {
	page, err := b.library().MovePage(p.ID, p.Revision, p.Collection)
	return b.libraryPageWrite(page, err)
}

func (b *appBackend) libraryPageWrite(page knowledge.Page, err error) (appwire.KnowledgePageWrite, error) {
	if err == nil {
		b.libraryChanged()
	}
	return appwire.KnowledgePageWrite{ID: page.ID, Revision: page.Revision}, libraryError(err)
}

func (b *appBackend) KnowledgeTopicsUpdate(p knowledge.TopicUpdate) (appwire.KnowledgeRevision, error) {
	rev, err := b.library().UpdateTopics(p)
	if err == nil {
		b.libraryChanged()
	}
	return appwire.KnowledgeRevision{Revision: rev}, libraryError(err)
}

func (b *appBackend) KnowledgeReview(p knowledge.ReviewRequest) (knowledge.ReviewResult, error) {
	r, err := b.library().ReviewPages(p)
	if err == nil && len(r.Pages) > 0 {
		b.libraryChanged()
	}
	return r, libraryError(err)
}
