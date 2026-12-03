package brain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/brain"
	"github.com/Agent-Field/codeaf/internal/afibrain/channels"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/automation"
)

func TestChannelActRenameWinsAndIsLearned(t *testing.T) {
	w := newWorld(t)
	if _, err := w.b.ChannelAct(ctx, personal, wire.ChannelActParams{ID: w.travel.ID, Rev: w.travel.Rev + 1, Act: "rename", Name: "trips"}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("stale rename: %v", err)
	}
	if _, err := w.b.ChannelAct(ctx, acme, wire.ChannelActParams{ID: w.travel.ID, Rev: w.travel.Rev, Act: "rename", Name: "trips"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another scope: %v", err)
	}
	if _, err := w.b.ChannelAct(ctx, personal, wire.ChannelActParams{ID: w.travel.ID, Rev: w.travel.Rev, Act: "rename", Name: "money"}); !errors.Is(err, store.ErrChannelNameTaken) {
		t.Fatalf("rename onto a taken name: %v", err)
	}
	row, err := w.b.ChannelAct(ctx, personal, wire.ChannelActParams{ID: w.travel.ID, Rev: w.travel.Rev, Act: "rename", Name: "#Trips"})
	if err != nil || row.Name != "trips" || row.Rev != w.travel.Rev+1 {
		t.Fatalf("renamed %+v %v", row, err)
	}
	yours, err := brain.RenamedByYou(ctx, w.st, personal, w.travel.ID)
	if err != nil || !yours {
		t.Fatalf("the rename is not on record as yours: %v %v", yours, err)
	}
	if other, _ := brain.RenamedByYou(ctx, w.st, personal, w.money.ID); other {
		t.Fatal("money was never renamed")
	}
	// The thread row now carries the new name.
	tr, _ := w.b.Threads(ctx, personal, wire.ThreadsListParams{Channel: w.travel.ID})
	if len(tr) != 1 || tr[0].Channel.Name != "trips" {
		t.Fatalf("thread row channel %+v", tr)
	}
}

func TestChannelActMuteSeenArchive(t *testing.T) {
	w := newWorld(t)
	p := w.post(t, w.trip.ID, "Return changed")
	row, err := w.b.ChannelAct(ctx, personal, wire.ChannelActParams{ID: w.travel.ID, Rev: w.travel.Rev, Act: "mute"})
	if err != nil || !row.Muted || !row.Unread {
		t.Fatalf("muted %+v %v", row, err)
	}
	row, err = w.b.ChannelAct(ctx, personal, wire.ChannelActParams{ID: w.travel.ID, Rev: row.Rev, Act: "seen", Seq: p.Seq})
	if err != nil || row.Unread {
		t.Fatalf("seen %+v %v", row, err)
	}
	if _, err := w.b.ChannelAct(ctx, personal, wire.ChannelActParams{ID: w.travel.ID, Rev: row.Rev - 1, Act: "archive"}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("stale archive: %v", err)
	}
	if _, err := w.b.ChannelAct(ctx, personal, wire.ChannelActParams{ID: w.travel.ID, Rev: row.Rev, Act: "archive"}); err != nil {
		t.Fatal(err)
	}
	l, _ := w.b.Channels(ctx, personal, wire.ChannelsListParams{})
	if l.Archived != 1 {
		t.Fatalf("archived %d", l.Archived)
	}
	if _, ok := channelNamed(l, "travel"); ok {
		t.Fatal("archived channel still listed")
	}
	if _, err := w.b.ChannelAct(ctx, personal, wire.ChannelActParams{ID: w.money.ID, Rev: w.money.Rev, Act: "explode"}); err == nil {
		t.Fatal("unknown act accepted")
	}
}

func TestAgentChannelDraftCreateSteerDelegate(t *testing.T) {
	w := newWorld(t)
	d, err := w.b.ChannelDraft(ctx, personal, "track AI news, 5 items every weekday at 8")
	if err != nil || d.Name != "ainews" || d.QuoteUSD == 0 || len(w.agents.drafted) != 1 {
		t.Fatalf("draft %+v %v", d, err)
	}
	row, autoID, err := w.b.ChannelCreate(ctx, personal, d)
	if err != nil || autoID != "auto_1" || row.Name != "ainews" || row.Origin != ab.OriginAgent {
		t.Fatalf("create %+v %s %v", row, autoID, err)
	}
	row, change, err := w.b.ChannelSteer(ctx, personal, row.ID, "also cover robotics")
	if err != nil || change != "Now also covers robotics." {
		t.Fatalf("steer %q %v", change, err)
	}
	// AgentJobs.Steer posts the change line itself; the brain never posts it twice.
	if posts, _ := w.st.Posts(ctx, personal, row.ID, 0, 0); len(posts) != 0 {
		t.Fatalf("the brain posted the steer change again: %+v", posts)
	}
	if _, _, err := w.b.ChannelSteer(ctx, acme, row.ID, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("steer another scope: %v", err)
	}
	bare := brain.New(brain.Deps{Store: w.st, Topics: w.svc})
	if _, err := bare.ChannelDraft(ctx, personal, "x"); !errors.Is(err, brain.ErrNoAgents) {
		t.Fatalf("draft without agents: %v", err)
	}
	if _, _, err := bare.ChannelSteer(ctx, personal, row.ID, "x"); !errors.Is(err, brain.ErrNoAgents) {
		t.Fatalf("steer without agents: %v", err)
	}
	row, change, err = w.b.ChannelApprove(ctx, personal, wire.ChannelApproveParams{ID: row.ID, PendingID: " pend_1 ", Approve: true})
	if err != nil || change == "" || row.Name != "ainews" || len(w.agents.approved) != 1 || w.agents.approved[0] != "pend_1" {
		t.Fatalf("approve %+v %q %v %v", row, change, err, w.agents.approved)
	}
	if posts, _ := w.st.Posts(ctx, personal, row.ID, 0, 0); len(posts) != 0 {
		t.Fatalf("the brain posted the approval again: %+v", posts)
	}
	if _, _, err := w.b.ChannelApprove(ctx, acme, wire.ChannelApproveParams{ID: row.ID, PendingID: "pend_1", Approve: true}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("approve another scope: %v", err)
	}
	if _, _, err := bare.ChannelApprove(ctx, personal, wire.ChannelApproveParams{ID: row.ID, PendingID: "pend_1"}); !errors.Is(err, brain.ErrNoAgents) {
		t.Fatalf("approve without agents: %v", err)
	}
}

func TestThreadMoveIsLearnedAndPlaceReadsItBack(t *testing.T) {
	w := newWorld(t)
	sig, _, err := w.st.InsertSignal(ctx, ab.Signal{Source: ab.SourceGmail, ExternalID: "m-dentist", Scope: personal,
		OccurredAt: *w.now, ReceivedAt: *w.now, Actors: []string{"desk@smiles.example"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.st.SetSignalTriage(ctx, personal, sig.ID, nil, w.loose.ID); err != nil {
		t.Fatal(err)
	}
	cur, _ := w.st.GetTopic(ctx, personal, w.loose.ID)
	if _, err := w.b.ThreadAct(ctx, personal, wire.ThreadActParams{ID: cur.ID, Rev: cur.Rev - 1, Act: "move", Channel: w.money.ID}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("stale move: %v", err)
	}
	if _, err := w.b.ThreadAct(ctx, acme, wire.ThreadActParams{ID: cur.ID, Rev: cur.Rev, Act: "move", Channel: w.money.ID}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("move in another scope: %v", err)
	}
	row, err := w.b.ThreadAct(ctx, personal, wire.ThreadActParams{ID: cur.ID, Rev: cur.Rev, Act: "move", Channel: w.money.ID})
	if err != nil || row.Channel == nil || row.Channel.ID != w.money.ID {
		t.Fatalf("moved %+v %v", row, err)
	}
	moves, err := brain.LearnedMoves(ctx, w.st, personal)
	if err != nil || len(moves) != 1 || moves[0] != (channels.LearnedMove{Kind: ab.KindGeneric, Actor: "desk@smiles.example", ChannelID: w.money.ID}) {
		t.Fatalf("learned %+v %v", moves, err)
	}
	chans := []channels.ChannelInfo{{ID: w.travel.ID, Name: "travel", Origin: ab.OriginAuto}, {ID: w.money.ID, Name: "money", Origin: ab.OriginAuto}}
	got := channels.Place(channels.ThreadInfo{Kind: ab.KindGeneric, Actors: []string{"desk@smiles.example"}}, chans, moves, "travel")
	if got.ChannelID != w.money.ID || got.Reason != "learned move" {
		t.Fatalf("place %+v", got)
	}
	// Moving it back to the home chat unlearns the move.
	w.tick(time.Minute)
	row, err = w.b.ThreadAct(ctx, personal, wire.ThreadActParams{ID: row.ID, Rev: row.Rev, Act: "move", Channel: ""})
	if err != nil || row.Channel != nil {
		t.Fatalf("moved home %+v %v", row, err)
	}
	if moves, _ := brain.LearnedMoves(ctx, w.st, personal); len(moves) != 0 {
		t.Fatalf("home move still places: %+v", moves)
	}
	if _, err := w.b.ThreadAct(ctx, personal, wire.ThreadActParams{ID: row.ID, Rev: row.Rev, Act: "move", Channel: w.trip.ID}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("move into a thread: %v", err)
	}
}

func TestThreadActResolveSeenMute(t *testing.T) {
	w := newWorld(t)
	p := w.post(t, w.offer.ID, "Offer extended")
	cur, _ := w.st.GetTopic(ctx, personal, w.offer.ID)
	row, err := w.b.ThreadAct(ctx, personal, wire.ThreadActParams{ID: cur.ID, Rev: cur.Rev, Act: "seen", Seq: p.Seq})
	if err != nil || row.Unread {
		t.Fatalf("seen %+v %v", row, err)
	}
	row, err = w.b.ThreadAct(ctx, personal, wire.ThreadActParams{ID: cur.ID, Rev: row.Rev, Act: "mute"})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := w.st.GetTopic(ctx, personal, cur.ID); !got.Muted {
		t.Fatal("not muted")
	}
	row, err = w.b.ThreadAct(ctx, personal, wire.ThreadActParams{ID: cur.ID, Rev: row.Rev, Act: "resolve"})
	if err != nil || row.State != string(ab.StateResolved) || row.DeskGroup != wire.GroupDone || row.Dot != wire.DotGray {
		t.Fatalf("resolved %+v %v", row, err)
	}
	if _, err := w.b.ThreadAct(ctx, personal, wire.ThreadActParams{ID: cur.ID, Rev: row.Rev, Act: "dismiss"}); err == nil {
		t.Fatal("a resolved thread was dismissed: the state machine was bypassed")
	}
	if _, err := w.b.ThreadAct(ctx, personal, wire.ThreadActParams{ID: w.loose.ID, Rev: w.loose.Rev, Act: "dismiss"}); err != nil {
		t.Fatal(err)
	}
}

func TestThreadReplyAnswersFromCurrentFactsAndRetriesThenFallsBack(t *testing.T) {
	w := newWorld(t)
	if _, err := w.st.AddFact(ctx, personal, store.MemoryInput{Subject: "Boston trip", Predicate: "prefers", Value: "aisle seats", Origin: ab.OriginUser}); err != nil {
		t.Fatal(err)
	}
	w.comp.replies = []string{"Your return is AC342.", "Still AC342, sorry."}
	posts, err := w.b.ThreadReply(ctx, personal, w.trip.ID, "what's my return flight?")
	if err != nil || len(posts) != 2 {
		t.Fatalf("reply %+v %v", posts, err)
	}
	if posts[0].Author != ab.AuthorMe || posts[1].Author != ab.AuthorAfi {
		t.Fatalf("authors %s %s", posts[0].Author, posts[1].Author)
	}
	answer := ab.Plain(posts[1].Item.Head)
	if strings.Contains(answer, "AC342") || !strings.Contains(answer, "UA902") {
		t.Fatalf("fallback %q", answer)
	}
	if len(w.comp.reqs) != 2 || !strings.Contains(w.comp.reqs[1].User, "V8") {
		t.Fatalf("retry did not name the violation: %d requests", len(w.comp.reqs))
	}
	user := w.comp.reqs[0].User
	was := strings.Index(user, "Was")
	if was < 0 || strings.Index(user, "AC342") < was || !strings.Contains(user, "return: UA902") ||
		!strings.Contains(user, "aisle seats") || !strings.Contains(user, "Rebook on the new return?") {
		t.Fatalf("context pack:\n%s", user)
	}

	w.comp.replies = []string{"UA902, leaving at 4:20 pm."}
	posts, err = w.b.ThreadReply(ctx, personal, w.trip.ID, "and the time?")
	if err != nil || ab.Plain(posts[1].Item.Head) != "UA902, leaving at 4:20 pm." || len(w.comp.reqs) != 3 {
		t.Fatalf("clean answer %+v %v", posts, err)
	}
	if v, _ := w.b.Thread(ctx, personal, w.trip.ID); len(v.Posts) != 4 {
		t.Fatalf("thread posts %d", len(v.Posts))
	}
	if _, err := w.b.ThreadReply(ctx, acme, w.trip.ID, "hi"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("reply in another scope: %v", err)
	}

	mute := brain.New(brain.Deps{Store: w.st, Topics: w.svc, Now: w.deps().Now})
	posts, err = mute.ThreadReply(ctx, personal, w.trip.ID, "hello?")
	if err != nil || len(posts) != 2 || !strings.Contains(ab.Plain(posts[1].Item.Head), "can't answer right now") {
		t.Fatalf("no completer %+v %v", posts, err)
	}
}

func TestAskAnswerRecordsTrustAndRecomputesTheRow(t *testing.T) {
	w := newWorld(t)
	v, _ := w.b.Thread(ctx, personal, w.trip.ID)
	ask := v.Asks[0]
	if _, err := w.b.AskAnswer(ctx, acme, wire.AskAnswerParams{AskID: ask.ID, Answer: "Yes"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another scope: %v", err)
	}
	got, err := w.b.AskAnswer(ctx, personal, wire.AskAnswerParams{AskID: ask.ID, Answer: "Yes", Always: true})
	if err != nil || got.Thread.ID != w.trip.ID || got.Thread.DeskGroup == wire.GroupNeedsYou || got.Receipt != nil {
		t.Fatalf("answered %+v %v", got, err)
	}
	if tr, _ := w.st.TrustOf(ctx, personal, "rebook"); tr.Level != automation.TrustTrusted {
		t.Fatalf("trust %+v", tr)
	}
	if _, err := w.b.AskAnswer(ctx, personal, wire.AskAnswerParams{AskID: ask.ID, Answer: "Yes"}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("answering twice: %v", err)
	}
	w.apply(t, topics.Update{Key: "offer:eleven", Kind: ab.KindMoneyOffer, NeedsYou: true, Question: "Take the annual plan?", ActionType: "accept_offer"})
	if _, err := w.st.RecordApproval(ctx, personal, "accept_offer", false); err != nil {
		t.Fatal(err)
	}
	v, _ = w.b.Thread(ctx, personal, w.offer.ID)
	got, err = w.b.AskAnswer(ctx, personal, wire.AskAnswerParams{AskID: v.Asks[0].ID, Answer: "No"})
	if err != nil || got.Thread.State == string(ab.StateWaitingYou) {
		t.Fatalf("no %+v %v", got, err)
	}
	if tr, _ := w.st.TrustOf(ctx, personal, "accept_offer"); tr.Level != automation.TrustAsksFirst || tr.Approved != 0 {
		t.Fatalf("demoted %+v", tr)
	}
}

func TestHomeReanchorLeavesAStubAndPagesRows(t *testing.T) {
	w := newWorld(t)
	first, err := w.b.PostThreadRow(ctx, personal, w.trip.ID, "", wire.GroupNeedsYou, *w.now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.b.PostThreadRow(ctx, personal, w.trip.ID, "Update on AC342:", wire.GroupNeedsYou, *w.now)
	if err != nil || second.Seq <= first.Seq || second.Type != wire.HomeThreadRow || second.ThreadID != w.trip.ID {
		t.Fatalf("second row %+v %v", second, err)
	}
	if strings.Contains(second.LeadIn, "AC342") || second.LeadIn == "" {
		t.Fatalf("lead-in speaks a superseded value: %q", second.LeadIn)
	}
	page, err := w.b.HomeItems(ctx, personal, wire.HomeItemsParams{Limit: 10})
	if err != nil || page.ChatID == "" || len(page.Items) != 2 {
		t.Fatalf("page %+v %v", page, err)
	}
	if stub := page.Items[0]; stub.Seq != first.Seq || stub.Type != wire.HomeStub || stub.ThreadID != w.trip.ID || !strings.Contains(stub.Text, "moved down") {
		t.Fatalf("stub %+v", stub)
	}
	if r := page.Rows[w.trip.ID]; r.Dot != wire.DotRed || page.NeedsYou != 1 {
		t.Fatalf("rows %+v needsYou %d", page.Rows, page.NeedsYou)
	}
	if _, err := w.b.PostThreadRow(ctx, acme, w.trip.ID, "", "", *w.now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("row in another scope: %v", err)
	}
	other, _ := w.b.HomeItems(ctx, acme, wire.HomeItemsParams{})
	if len(other.Items) != 0 || other.ChatID == page.ChatID {
		t.Fatalf("another scope's home %+v", other)
	}
}

func TestHomeSendQuotedAnswersInTheThreadAndGeneralUsesMemoryOnly(t *testing.T) {
	w := newWorld(t)
	w.comp.replies = []string{"Rebooking is open until 10 am."}
	items, err := w.b.HomeSend(ctx, personal, wire.HomeSendParams{Text: "can I still rebook?", QuotedThreadID: w.trip.ID})
	if err != nil || len(items) != 2 || items[0].Author != "me" || items[1].Author != "afi" || items[1].Text != "Rebooking is open until 10 am." {
		t.Fatalf("quoted send %+v %v", items, err)
	}
	if items[0].ThreadID != w.trip.ID {
		t.Fatalf("quoted message lost its thread %+v", items[0])
	}
	if v, _ := w.b.Thread(ctx, personal, w.trip.ID); len(v.Posts) != 2 {
		t.Fatalf("thread posts %d, want 2", len(v.Posts))
	}
	w.comp.replies = []string{"Hello."}
	items, err = w.b.HomeSend(ctx, personal, wire.HomeSendParams{Text: "hi afi"})
	if err != nil || len(items) != 2 || items[1].Text != "Hello." {
		t.Fatalf("general send %+v %v", items, err)
	}
	if u := w.comp.reqs[len(w.comp.reqs)-1].User; strings.Contains(u, "Boston") || strings.Contains(u, "UA902") {
		t.Fatalf("general chat carried a thread:\n%s", u)
	}
	if _, err := w.b.HomeSend(ctx, personal, wire.HomeSendParams{Text: "x", QuotedThreadID: "tp_nope"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("quote a missing thread: %v", err)
	}
	page, _ := w.b.HomeItems(ctx, personal, wire.HomeItemsParams{})
	if len(page.Items) != 4 {
		t.Fatalf("home items %d, want 4 (no orphan from the refused send)", len(page.Items))
	}
}

func TestWhatsNewSpeaksARundownThenRowsAndMarksSeen(t *testing.T) {
	w := newWorld(t)
	w.post(t, w.trip.ID, "Return changed")
	items, err := w.b.WhatsNew(ctx, personal)
	if err != nil || len(items) < 2 {
		t.Fatalf("whats new %+v %v", items, err)
	}
	if items[0].Type != wire.HomeRundown || !strings.HasPrefix(items[0].Text, "1 needs you: Boston trip.") || strings.Contains(items[0].Text, "AC342") {
		t.Fatalf("rundown %+v", items[0])
	}
	if items[1].Type != wire.HomeThreadRow || items[1].ThreadID != w.trip.ID || items[1].Group != wire.GroupNeedsYou {
		t.Fatalf("first row %+v", items[1])
	}
	for _, it := range items[2:] {
		if it.Group != "moving" {
			t.Fatalf("row after needs you %+v", it)
		}
	}
	if tr, _ := w.st.GetTopic(ctx, personal, w.trip.ID); tr.Unread() {
		t.Fatal("what's new did not mark the thread seen")
	}
	w.tick(time.Minute)
	again, err := w.b.WhatsNew(ctx, personal)
	if err != nil || len(again) != 1 || again[0].Text != "Nothing new." {
		t.Fatalf("second rundown %+v %v", again, err)
	}
}

func TestTodayMapsSectionsToRows(t *testing.T) {
	w := newWorld(t)
	w.post(t, w.offer.ID, "Offer extended")
	v, err := w.b.Today(ctx, personal)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.NeedsYou) != 1 || v.NeedsYou[0].ID != w.trip.ID || len(v.Moving) != 1 || v.Moving[0].ID != w.offer.ID || v.Fyi != 1 {
		t.Fatalf("today %+v", v)
	}
	w.tick(25 * time.Hour)
	v, _ = w.b.Today(ctx, personal)
	if len(v.StillOpen) != 1 || v.StillOpen[0].ID != w.trip.ID || len(v.NeedsYou) != 0 {
		t.Fatalf("still open %+v", v)
	}
	if _, err := w.st.UpdateTopic(ctx, personal, w.loose.ID, w.loose.Rev, func(x *ab.Topic) error { x.State = ab.StateResolved; return nil }); err != nil {
		t.Fatal(err)
	}
	if v, _ = w.b.Today(ctx, personal); v.FoldedToday != 1 {
		t.Fatalf("folded today %d", v.FoldedToday)
	}
}

func TestMemoryListEditForget(t *testing.T) {
	w := newWorld(t)
	f, err := w.st.AddFact(ctx, personal, store.MemoryInput{Subject: "me", Predicate: "home airport", Value: "EWR", Origin: ab.OriginUser})
	if err != nil {
		t.Fatal(err)
	}
	v, err := w.b.Memory(ctx, personal)
	if err != nil || len(v.Facts) != 1 {
		t.Fatalf("memory %+v %v", v, err)
	}
	edited, err := w.b.MemoryEdit(ctx, personal, f.ID, "JFK")
	if err != nil || edited.Value != "JFK" {
		t.Fatalf("edit %+v %v", edited, err)
	}
	if _, err := w.b.MemoryEdit(ctx, acme, edited.ID, "LGA"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("edit across scope: %v", err)
	}
	if err := w.b.MemoryForget(ctx, personal, edited.ID); err != nil {
		t.Fatal(err)
	}
	if v, _ := w.b.Memory(ctx, personal); len(v.Facts) != 0 {
		t.Fatalf("forgotten fact still listed %+v", v.Facts)
	}
}

func TestStatusReadsTheMeterAndDegradesWithoutIt(t *testing.T) {
	w := newWorld(t)
	s, err := w.b.Status(ctx, personal)
	if err != nil || s.Model != "flash" || s.SpendTodayUSD != 0.42 || s.CapUSD != 2 || s.PingsToday != 3 || s.Backfill == nil || !s.Backfill.Done {
		t.Fatalf("status %+v %v", s, err)
	}
	bare := brain.New(brain.Deps{Store: w.st, Topics: w.svc, Model: "flash"})
	s, err = bare.Status(ctx, personal)
	if err != nil || s.Model != "flash" || s.SpendTodayUSD != 0 || s.Backfill != nil {
		t.Fatalf("bare status %+v %v", s, err)
	}
}

// The host builds the brain before the runner, which supplies the Meter;
// agents may arrive late too.
func TestSetMeterAndSetAgentsBindLate(t *testing.T) {
	w := newWorld(t)
	b := brain.New(brain.Deps{Store: w.st, Topics: w.svc, Model: "flash"})
	if _, err := b.ChannelDraft(ctx, personal, "track AI news"); !errors.Is(err, brain.ErrNoAgents) {
		t.Fatalf("draft before agents: %v", err)
	}
	b.SetMeter(fakeMeter{})
	b.SetAgents(w.agents)
	s, err := b.Status(ctx, personal)
	if err != nil || s.SpendTodayUSD != 0.42 || s.PingsToday != 3 {
		t.Fatalf("status after SetMeter %+v %v", s, err)
	}
	if d, err := b.ChannelDraft(ctx, personal, "track AI news"); err != nil || d.Name != "ainews" {
		t.Fatalf("draft after SetAgents %+v %v", d, err)
	}
}

// The host's AfiDeps carry a Store but no Topic service; New makes one.
func TestNewFromHostDepsWithoutTopics(t *testing.T) {
	w := newWorld(t)
	b := brain.New(brain.Deps{Store: w.st, Completer: w.comp, Now: w.deps().Now, Loc: time.UTC, Model: "flash"})
	v, err := b.Today(ctx, personal)
	if err != nil || len(v.NeedsYou) != 1 || v.NeedsYou[0].ID != w.trip.ID {
		t.Fatalf("today without Deps.Topics %+v %v", v, err)
	}
}

// Afi talks like a chief of staff: a reply never re-asks a question already
// put to the person (P2), and a steer post is an update of at most two
// sentences.
func TestReplyNeverReAsksAndSteerPostsAShortUpdate(t *testing.T) {
	w := newWorld(t)
	w.comp.replies = []string{"UA902 is your return. Rebook on the new return?", "I'd rebook on UA902 now; I can do it."}
	posts, err := w.b.ThreadReply(ctx, personal, w.trip.ID, "what now?")
	if err != nil || ab.Plain(posts[1].Item.Head) != "I'd rebook on UA902 now; I can do it." {
		t.Fatalf("reply %+v %v", posts, err)
	}
	if len(w.comp.reqs) != 2 || !strings.Contains(w.comp.reqs[1].User, "P2") {
		t.Fatalf("re-ask was not retried: %d requests", len(w.comp.reqs))
	}
	w.agents.change = "I added robotics. I dropped crypto. I moved it to 9 am."
	row, change, err := w.b.ChannelSteer(ctx, personal, w.news.ID, "robotics, no crypto, 9am")
	if err != nil || change != "I added robotics. I dropped crypto." {
		t.Fatalf("steer change %q %v", change, err)
	}
	if posts, _ := w.st.Posts(ctx, personal, row.ID, 0, 0); len(posts) != 0 {
		t.Fatalf("the brain posted the steer change again: %+v", posts)
	}
}

// Review fixes: a negated answer is never an approval; a value that came
// back is current, not "was"; an old value in an earlier post never reaches
// the prompt as current text; the person's message is not sent twice.
func TestNegatedAnswersOldPostsAndValuesThatCameBack(t *testing.T) {
	w := newWorld(t)
	v, _ := w.b.Thread(ctx, personal, w.trip.ID)
	if _, err := w.b.AskAnswer(ctx, personal, wire.AskAnswerParams{AskID: v.Asks[0].ID, Answer: "do not book it"}); err != nil {
		t.Fatal(err)
	}
	if tr, _ := w.st.TrustOf(ctx, personal, "rebook"); tr.Level != automation.TrustAsksFirst || tr.Approved != 0 {
		t.Fatalf("a negated answer was an approval: %+v", tr)
	}

	w.post(t, w.trip.ID, "Your return was AC342 before the cancellation")
	w.comp.replies = []string{"UA902 it is."}
	if _, err := w.b.ThreadReply(ctx, personal, w.trip.ID, "remind me of the return"); err != nil {
		t.Fatal(err)
	}
	user := w.comp.reqs[0].User
	if strings.Count(user, "remind me of the return") != 1 {
		t.Fatalf("message sent twice:\n%s", user)
	}
	posts := user[strings.Index(user, "Recent posts"):]
	if strings.Contains(posts, "AC342") {
		t.Fatalf("an old value reached the prompt's posts:\n%s", posts)
	}

	cur, _ := w.st.GetTopic(ctx, personal, w.offer.ID)
	for _, val := range []string{"monthly plan", "annual plan"} {
		res, err := w.st.SetFact(ctx, personal, cur.ID, cur.Rev, store.FactInput{Slot: "offer", Value: val})
		if err != nil {
			t.Fatal(err)
		}
		cur.Rev = res.Rev
	}
	ov, _ := w.b.Thread(ctx, personal, w.offer.ID)
	if got := ov.Body.Slots["offer"]; got.Value != "annual plan" || len(got.Was) != 1 || got.Was[0] != "monthly plan" {
		t.Fatalf("offer slot %+v", got)
	}
}

// An answer that leaves nothing for anyone to do ends the thread: no open
// question, no next step and nothing scheduled. A thread with a step left
// (Afi's, someone's, or a time) stays open.
func TestAnAnswerThatClosesTheCaseResolvesTheThread(t *testing.T) {
	w := newWorld(t)
	exp := w.apply(t, topics.Update{Key: "expense:ride-9", Kind: ab.KindExpense, Title: "Ride receipt", NeedsYou: true,
		Question: "Expense the US$18.40 ride?", Options: []string{"Expense it", "Personal"}, Recommended: "Expense it",
		ClosesOn: []string{"Expense it", "Personal"}})
	v, _ := w.b.Thread(ctx, personal, exp.ID)
	got, err := w.b.AskAnswer(ctx, personal, wire.AskAnswerParams{AskID: v.Asks[0].ID, Answer: "Expense it"})
	if err != nil || got.Thread.State != string(ab.StateResolved) {
		t.Fatalf("an answer that closes the case kept the thread %q: %v", got.Thread.State, err)
	}
	// An answer that starts more work leaves the thread open, even with no
	// next step written down yet.
	cand := w.apply(t, topics.Update{Key: "cand:odile-k", Kind: ab.KindGeneric, Title: "Odile K., staff engineer", NeedsYou: true,
		Question: "Set up a first call with Odile?", Options: []string{"Yes, Tue afternoon", "Pass"}, Recommended: "Yes, Tue afternoon",
		ClosesOn: []string{"Pass"}})
	v, _ = w.b.Thread(ctx, personal, cand.ID)
	got, err = w.b.AskAnswer(ctx, personal, wire.AskAnswerParams{AskID: v.Asks[0].ID, Answer: "Yes, Tue afternoon"})
	if err != nil || !ab.TopicState(got.Thread.State).Open() {
		t.Fatalf("an answer that starts more work closed the thread: %q %v", got.Thread.State, err)
	}
}

// A channel proposal is the home chat's question, anchored on a thread: its
// answer leaves the thread as it was, even a thread with no next step.
func TestAnsweringAChannelProposalLeavesItsAnchorAlone(t *testing.T) {
	w := newWorld(t)
	th := w.apply(t, topics.Update{Key: "fyi:offsite", Kind: ab.KindGeneric, Title: "Offsite notes",
		Facts: []store.FactInput{{Slot: "status", Value: "notes shared"}}})
	ask, err := w.st.OpenAsk(ctx, personal, th.Rev, store.Ask{TopicID: th.ID, Kind: store.AskChannelCreate,
		Question: "3 events threads have no channel yet. Start #events?", Options: []string{"Start #events", "Not now"}, Recommended: "Start #events"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := w.b.AskAnswer(ctx, personal, wire.AskAnswerParams{AskID: ask.ID, Answer: "Start #events"})
	if err != nil || got.Thread.State != string(th.State) {
		t.Fatalf("answering the proposal moved its anchor from %s to %q: %v", th.State, got.Thread.State, err)
	}
}
