package main

// ── AN ORGANIZATION RUNNER CHAT, ANSWERED HERE ─────────────────────────────
//
// appwire checks the fence against the organization's server before it asks
// anything of this half (org_chat_local.go): the chat is the caller's, its
// run_on names this computer, the pane says it runs here and nothing in
// local_cannot stops it. This half then does what chats.start does for a
// paired computer's first turn (app_chat_start.go), on every turn:
//
//   - IT QUOTES BEFORE IT SPENDS. Without an approval it prices the message
//     on the chat's model with the person's own key and keeps the estimate
//     for one use; with it, it prices again and refuses a higher price.
//   - THE TURN IS HELD TO THE ESTIMATE. The provider's quote ceiling binds
//     the submit with the approval's client id ([appTurnQuoteContext]), and
//     that id is refused if it is ever submitted again.
//   - THE CONVERSATION STAYS HERE: the chat's turns run in one local agent,
//     remembered by connection, workstream and chat.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/session"
)

// Runner chats open a full local agent with its tool schemas, skill catalog
// and workspace context. Reserve for that context before asking for approval;
// the provider still counts the actual request against the approved ceiling.
const orgLocalChatContextBytes = 128 << 10

var _ appwire.OrgChatLocalRunner = (*appBackend)(nil)

// OrgRunnerID is this computer's runner id: the machine name its runner
// registers with (appFactoryHost.runWorker).
func (b *appBackend) OrgRunnerID() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(name)
}

// orgLocalKey is the state key of a runner chat's local agent.
func orgLocalKey(t appwire.OrgChatLocalTurn) string {
	return t.Connection + "\x00" + t.ID + "\x00" + t.Chat
}

// A priced turn may lose documents while it runs. Newly shared or edited
// documents need another quote, even if the current model has budget left.
func orgLocalEvidenceReader(t appwire.OrgChatLocalTurn) func(context.Context) string {
	persona := t.Persona
	if t.ReadTaskPages == nil || len(t.TaskPages) == 0 {
		if persona != "" {
			return func(context.Context) string { return persona }
		}
		return nil
	}
	fingerprint := func(page api.TaskContextPage) [32]byte {
		return sha256.Sum256([]byte(page.Title + "\x00" + page.Markdown))
	}
	type approvedPage struct {
		digest   [32]byte
		approved api.TaskContextPage
	}
	currentHashes := make(map[string][32]byte, len(t.TaskPages))
	for _, page := range t.TaskPages {
		currentHashes[page.ID] = fingerprint(page)
	}
	approved := make(map[string]approvedPage, len(t.TaskPages))
	for _, page := range boundedProjectEvidence(t.TaskPages) {
		approved[page.ID] = approvedPage{currentHashes[page.ID], page}
	}
	read := t.ReadTaskPages
	return func(ctx context.Context) string {
		ctx, cancel := context.WithTimeout(ctx, privateProjectContextWithin)
		defer cancel()
		pages, err := read(ctx)
		if err != nil {
			return persona
		}
		var stillShared []api.TaskContextPage
		for _, page := range pages {
			if expected, ok := approved[page.ID]; ok && expected.digest == fingerprint(page) {
				stillShared = append(stillShared, expected.approved)
			}
		}
		return persona + renderProjectEvidence(stillShared)
	}
}

// The durable receipt names the message and signer, independently of the
// evidence fingerprint that limits its first dispatch.
func orgLocalDigest(t appwire.OrgChatLocalTurn, model string) [32]byte {
	return sha256.Sum256([]byte("org-chat-local\x00" + orgLocalKey(t) + "\x00" + t.Signer + "\x00" + model + "\x00" + t.Workspace + "\x00" + t.Text))
}

// Include the local billing credential in an opaque per-chat fingerprint.
// The credential never leaves this process. No fingerprint grants a send:
// the caller must still return a fresh, one-use quote every time.
func orgLocalTerms(t appwire.OrgChatLocalTurn, model, runner, credential string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{
		"own-openrouter-key-v1", orgLocalKey(t), t.Signer, runner, model, t.Workspace, t.Persona, credential,
	}, "\x00"))))
}

// orgLocalFolder is the folder a runner chat's turn runs in, and whether it
// is the home folder. A NEW CHAT NAMES ITS OWN PROJECT FOLDER, or is given its
// project's default one when its desk sends none ([orgLocalTurnFolder]): never
// none, never the home folder, a disk's root, the folder home folders are in or one
// of the system's own top-level folders, and never a file. A chat that runs
// already keeps its folder (resumed): its home folder is kept and said
// (home_folder), and a folder that is gone is said as such (folder_missing).
func orgLocalFolder(path string, resumed bool) (string, bool, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false, err
	}
	path = strings.TrimSpace(path)
	if resumed && path == "" {
		// An agent kept before folders were chosen ran in the home folder.
		path = home
	}
	if !filepath.IsAbs(path) {
		return "", false, appwire.Errorf(appwire.CodeConflict, "choose a local project folder before sending")
	}
	folder := filepath.Clean(path)
	dir, err := os.Stat(folder)
	switch {
	case err != nil && resumed && errors.Is(err, fs.ErrNotExist):
		return "", false, appwire.Errorf(appwire.CodeFolderMissing, "this chat's folder %s is missing: put it back, or start a new chat in another folder", folder)
	case err != nil && errors.Is(err, fs.ErrNotExist):
		return "", false, appwire.Errorf(appwire.CodeBadParams, "the folder %s does not exist; choose another", folder)
	case err != nil:
		return "", false, appwire.Errorf(appwire.CodeConflict, "this computer cannot open %s: %v", folder, err)
	case !dir.IsDir() && resumed:
		return "", false, appwire.Errorf(appwire.CodeFolderMissing, "this chat's folder %s is no longer a folder: put it back, or start a new chat in another folder", folder)
	case !dir.IsDir():
		return "", false, appwire.Errorf(appwire.CodeBadParams, "%s is a file; choose a project folder", folder)
	}
	root, err := os.Stat(home)
	if err != nil {
		return "", false, err
	}
	isHome := os.SameFile(root, dir)
	switch {
	case isHome && !resumed:
		return "", false, appwire.Errorf(appwire.CodeConflict, "choose a project folder other than your home folder")
	case !isHome && orgLocalTooBroad(folder, dir, home):
		return "", false, appwire.Errorf(appwire.CodeConflict, "choose a project folder, not %s: it holds far more than one project", folder)
	}
	return folder, isHome, nil
}

// orgLocalSystemFolders are the top-level folders of macOS and Linux that
// hold the system, other people or other disks, never one project. macOS's
// volume folders are named too: its data volume shares the system volume's
// device number, so the mount test cannot see it.
var orgLocalSystemFolders = []string{
	"/", "/Applications", "/Library", "/System", "/Users", "/Volumes", "/private", "/cores",
	"/System/Volumes", "/System/Volumes/Data",
	"/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib64", "/media", "/mnt", "/opt", "/proc",
	"/root", "/run", "/sbin", "/snap", "/srv", "/sys", "/tmp", "/usr", "/var",
}

// orgLocalTooBroad is whether folder (dir, as read) is a disk's root, a disk
// mounted on another folder, the folder home folders are in, a folder that
// holds the home folder, or one of orgLocalSystemFolders, by the folder itself
// rather than its spelling, so a link to one is refused too.
func orgLocalTooBroad(folder string, dir fs.FileInfo, home string) bool {
	if filepath.Dir(folder) == folder {
		return true
	}
	for _, broad := range append([]string{filepath.Dir(home)}, orgLocalSystemFolders...) {
		if info, err := os.Stat(broad); err == nil && os.SameFile(info, dir) {
			return true
		}
	}
	return orgLocalMountPoint(folder, dir) || orgLocalHoldsHome(folder, dir, home)
}

// orgLocalMountPoint is whether folder (dir, as read) is where a disk is
// mounted (/Volumes/<disk>, /mnt/<disk>, /media/<you>/<disk>): its device is
// not its parent's. A link is read where it leads.
func orgLocalMountPoint(folder string, dir fs.FileInfo) bool {
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return false
	}
	parent := filepath.Dir(real)
	if parent == real {
		return true
	}
	above, err := os.Stat(parent)
	if err != nil {
		return false
	}
	device, _, _, known := appFileIdentity(dir)
	parentDevice, _, _, parentKnown := appFileIdentity(above)
	return known && parentKnown && device != parentDevice
}

// orgLocalHoldsHome is whether folder (dir, as read) holds the home folder:
// it is one of the home folder's own parents, or the home folder is in it
// under another name, as macOS's data volume (/System/Volumes/Data) holds
// every home folder again under its own Users folder.
func orgLocalHoldsHome(folder string, dir fs.FileInfo, home string) bool {
	self, err := os.Stat(home)
	if err != nil {
		return false
	}
	for above := filepath.Dir(home); ; above = filepath.Dir(above) {
		if info, err := os.Stat(above); err == nil && os.SameFile(info, dir) {
			return true
		}
		if filepath.Dir(above) == above {
			break
		}
	}
	parts := strings.Split(strings.Trim(filepath.ToSlash(filepath.Clean(home)), "/"), "/")
	for i := range parts {
		inside := filepath.Join(append([]string{folder}, parts[i:]...)...)
		if info, err := os.Lstat(inside); err == nil && os.SameFile(info, self) {
			return true
		}
	}
	return false
}

// RunOrgChatLocal quotes a runner chat's turn, or runs it on its approval.
func (b *appBackend) RunOrgChatLocal(t appwire.OrgChatLocalTurn) (appwire.OrgChatLocalResult, error) {
	model := t.Model
	if model == "" {
		model = appDefaultModel()
	}
	if model == "" {
		return appwire.OrgChatLocalResult{}, appwire.Errorf(appwire.CodeConflict, "choose a model for this chat")
	}
	ctx, cancel := context.WithTimeout(context.Background(), appChatStartWithin)
	defer cancel()
	if t.CheckSigner == nil || t.Signer == "" {
		return appwire.OrgChatLocalResult{}, appwire.Errorf(appwire.CodeConflict, "confirm who is signed in before sending in this chat")
	}
	key := orgLocalKey(t)
	var agent string
	if err := b.state.read(func(f *appStateFile) { agent = f.OrgLocalChats[key] }); err != nil {
		return appwire.OrgChatLocalResult{}, err
	}
	if agent != "" {
		a, err := b.find(agent)
		var wire *appwire.Error
		switch {
		case err == nil:
			b.locked(func() { t.Workspace = a.view.Workspace })
		case errors.As(err, &wire) && wire.Code == appwire.CodeNotFound:
			agent = ""
		default:
			return appwire.OrgChatLocalResult{}, err
		}
	}
	// A correction belongs to the already approved turn, never a new send.
	// The session keeps that turn's ceiling even on late delivery.
	if t.Steer {
		if agent == "" || t.Approval != "" {
			return appwire.OrgChatLocalResult{}, appwire.Errorf(appwire.CodeConflict, "no running turn to steer")
		}
		if err := t.CheckSigner(); err != nil {
			return appwire.OrgChatLocalResult{}, err
		}
		if err := b.Steer(agent, t.Text, ""); err != nil {
			return appwire.OrgChatLocalResult{}, err
		}
		return appwire.OrgChatLocalResult{Agent: agent}, nil
	}
	// A NEW CHAT A DESK SENDS NO FOLDER FOR RUNS IN ITS PROJECT'S OWN FOLDER, the
	// one the newer desk proposes, never the home folder
	// (app_org_chat_default_folder.go). It is the same folder for the quote and
	// the approval, which are both bound to it.
	named, err := orgLocalTurnFolder(t, agent != "")
	if err != nil {
		return appwire.OrgChatLocalResult{}, err
	}
	folder, home, err := orgLocalFolder(named, agent != "")
	if err != nil {
		return appwire.OrgChatLocalResult{}, err
	}
	t.Workspace = folder
	_, sources, err := b.modelRows()
	if err != nil {
		return appwire.OrgChatLocalResult{}, err
	}
	service, _ := sources.For(model)
	terms := orgLocalTerms(t, model, b.OrgRunnerID(), service.Key)
	projectContext := t.Persona + privateProjectEvidence(t.TaskPages)
	priced := appwire.ChatStartParams{Model: model, Text: t.Text + projectContext}
	digest := orgLocalDigest(t, model)
	evidence := sha256.Sum256([]byte(terms + "\x00" + agent + "\x00" + projectContext))
	if err := t.CheckSigner(); err != nil {
		return appwire.OrgChatLocalResult{}, err
	}
	if t.Approval == "" {
		usd, _, err := b.chatStartPrice(ctx, priced, orgLocalChatContextBytes)
		if err != nil {
			return appwire.OrgChatLocalResult{}, err
		}
		if err := t.CheckSigner(); err != nil {
			return appwire.OrgChatLocalResult{}, err
		}
		estimate, err := b.keepChatQuoteWithEvidence(digest, evidence, usd)
		return appwire.OrgChatLocalResult{Estimate: estimate, Terms: terms, Workspace: folder, HomeFolder: home}, err
	}

	quote, err := b.takeChatQuote(t.Approval, digest, evidence)
	if err != nil {
		return appwire.OrgChatLocalResult{}, err
	}
	if quote.cell != "" {
		return appwire.OrgChatLocalResult{Agent: quote.cell}, nil
	}
	usd, rates, err := b.chatStartPrice(ctx, priced, orgLocalChatContextBytes)
	if err != nil {
		return appwire.OrgChatLocalResult{}, err
	}
	if usd > quote.usd {
		return appwire.OrgChatLocalResult{}, appwire.Errorf(appwire.CodeConflict, "the model price changed. Get a new estimate")
	}
	budget := &provider.QuoteBudget{
		ID: t.Approval, Model: model, USD: quote.usd,
		PromptPerMillion: rates.Prompt * 1e6, CompletionPerMillion: rates.Output * 1e6,
	}
	if err := t.CheckSigner(); err != nil {
		return appwire.OrgChatLocalResult{}, err
	}
	readProject := orgLocalEvidenceReader(t)
	// What the turn spends is posted to the workstream as each model call
	// settles, in the person's name, with the chat's id.
	budget.SaveSpend = (&orgSpendPoster{key: t.Approval, post: b.postOrgChatSpend(t.Connection, t.ID, t.Chat)}).save

	if agent != "" {
		release := holdTurnQuote(budget, readProject, t.CheckSigner)
		_, err := b.SendWith(agent, t.Text, t.Approval, nil)
		if err == nil && !turnQuoteUsed(t.Approval) {
			// The turn started without passing the ceiling (a conversation
			// not held in this process): it is stopped, never left to spend.
			_ = b.Stop(agent)
			release()
			return appwire.OrgChatLocalResult{}, appwire.Errorf(appwire.CodeConflict, "this chat cannot be held to its estimate here")
		}
		if err == nil {
			b.finishChatStartQuote(t.Approval, agent)
			return appwire.OrgChatLocalResult{Agent: agent}, nil
		}
		release()
		// If the agent was just deleted, re-quote the new folder and agent.
		return appwire.OrgChatLocalResult{}, err
	}
	// The new agent submits its first turn asynchronously. Leave the
	// context with its one-shot approval until the local submit takes it.
	release := holdTurnQuote(budget, readProject, t.CheckSigner)
	made, err := b.createRemoteChat(appwire.CreateAsk{Model: model, Text: t.Text, ClientID: t.Approval, Workspace: folder}, nil, budget)
	if err != nil {
		release()
		return appwire.OrgChatLocalResult{}, err
	}
	// A failed bootstrap may never submit. Expire the held scope and mark
	// the approval used so a late submit can't run without it.
	approval := t.Approval
	time.AfterFunc(appChatQuoteTTL, func() { _, _ = appTurnQuoteTake(approval) })
	b.finishChatStartQuote(t.Approval, made.ID)
	_ = b.state.write(func(f *appStateFile) error {
		if f.OrgLocalChats == nil {
			f.OrgLocalChats = map[string]string{}
		}
		f.OrgLocalChats[key] = made.ID
		return nil
	})
	return appwire.OrgChatLocalResult{Agent: made.ID}, nil
}

// appTurnQuotes are the quotes kept for later turns of runner chats, by the
// approval the turn is submitted with. A used one stays, so its client id is
// refused if it is submitted again (a retry needs a fresh estimate).
var appTurnQuotes = struct {
	sync.Mutex
	held map[string]*appTurnQuote
	used []string
}{held: map[string]*appTurnQuote{}}

type appTurnQuote struct {
	q           *provider.QuoteBudget
	readProject func(context.Context) string
	checkSigner func() error
	used        bool
}

// appTurnQuotesUsedMost is how many used approvals are remembered.
const appTurnQuotesUsedMost = 1024

// holdTurnQuote keeps q for the submit with its id; release forgets it if no
// submit used it.
func holdTurnQuote(q *provider.QuoteBudget, readProject func(context.Context) string, checkSigner func() error) (release func()) {
	appTurnQuotes.Lock()
	defer appTurnQuotes.Unlock()
	appTurnQuotes.held[q.ID] = &appTurnQuote{q: q, readProject: readProject, checkSigner: checkSigner}
	return func() {
		appTurnQuotes.Lock()
		defer appTurnQuotes.Unlock()
		if got := appTurnQuotes.held[q.ID]; got != nil && !got.used {
			delete(appTurnQuotes.held, q.ID)
		}
	}
}

// turnQuoteUsed is whether a submit took the turn quote kept for id.
func turnQuoteUsed(id string) bool {
	appTurnQuotes.Lock()
	defer appTurnQuotes.Unlock()
	got := appTurnQuotes.held[id]
	return got != nil && got.used
}

// appTurnQuoteTake marks the held quote for clientID used and reports whether
// it already was, forgetting the oldest used quotes past appTurnQuotesUsedMost.
func appTurnQuoteTake(clientID string) (*appTurnQuote, bool) {
	appTurnQuotes.Lock()
	defer appTurnQuotes.Unlock()
	got := appTurnQuotes.held[clientID]
	if got == nil || got.used {
		return nil, got != nil
	}
	taken := *got
	got.used, got.readProject, got.checkSigner = true, nil, nil
	appTurnQuotes.used = append(appTurnQuotes.used, clientID)
	if len(appTurnQuotes.used) > appTurnQuotesUsedMost {
		delete(appTurnQuotes.held, appTurnQuotes.used[0])
		appTurnQuotes.used = appTurnQuotes.used[1:]
	}
	return &taken, false
}

// appTurnQuoteContext binds a held turn quote to the submit with its id,
// else defers to first (a new chat's first-turn quote).
func appTurnQuoteContext(first func(context.Context, string) (context.Context, error)) func(context.Context, string) (context.Context, error) {
	return func(ctx context.Context, clientID string) (context.Context, error) {
		got, used := appTurnQuoteTake(clientID)
		switch {
		case used:
			return nil, appwire.Errorf(appwire.CodeConflict, "get a new estimate for this message")
		case got != nil:
			if got.checkSigner != nil {
				if err := got.checkSigner(); err != nil {
					return nil, err
				}
				ctx = provider.WithRequestAttemptCheck(ctx, func(context.Context) error {
					return got.checkSigner()
				})
			}
			return session.WithPrivateProjectTaskContext(provider.WithQuoteBudget(ctx, got.q), got.readProject), nil
		case first != nil:
			return first(ctx, clientID)
		}
		return ctx, nil
	}
}

// orgSpendPoster posts what one quoted turn has spent, as each model call
// settles ([provider.QuoteBudget.SaveSpend]): the new amount since the last
// post, under key-<n>, so the server counts each once however often a post is
// sent again.
type orgSpendPoster struct {
	key    string
	post   func(usd float64, key string)
	mu     sync.Mutex
	posted float64
	n      int
}

// save never holds the quote: a post that fails is retried apart from it.
func (p *orgSpendPoster) save(spent float64, _ error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	usd := spent - p.posted
	if !(usd > 1e-9) {
		return nil
	}
	p.posted = spent
	p.n++
	p.post(usd, p.key+"-"+strconv.Itoa(p.n))
	return nil
}

// orgSpendTries is how often one spend post is sent before it is logged
// as lost.
const orgSpendTries = 5

// postOrgChatSpend sends one runner chat turn's spend to its workstream in
// the background, again on failure under the same key.
func (b *appBackend) postOrgChatSpend(connection, project, chat string) func(float64, string) {
	return func(usd float64, key string) {
		req, err := appwire.OrgWorkstreamSpendRequest(appwire.OrgWorkstreamSpendParams{ID: project, USD: usd, Chat: chat, Key: key})
		if err != nil {
			slog.Error("runner chat spend not posted", "chat", chat, "usd", usd, "error", err)
			return
		}
		guard.Go("runner chat spend", func() {
			wait := time.Second
			for try := 1; ; try++ {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				var out appwire.OrgWorkstreamSpend
				err := b.FactoryOrgCall(ctx, connection, req, &out)
				cancel()
				if err == nil {
					return
				}
				if try == orgSpendTries {
					slog.Error("runner chat spend not posted", "chat", chat, "usd", usd, "error", err)
					return
				}
				time.Sleep(wait)
				wait *= 2
			}
		})
	}
}
