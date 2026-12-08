package serve

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A HOSTED CHAT CREATE CAN BE SENT AGAIN. A window that made a chat and lost
// the answer (a dropped connection, a laptop that slept) does not know the
// chat exists, so its next try would make a second one and run the same first
// message in both. A create sent with ?operation=<key> makes at most one chat
// for that key of the signed-in caller: a repeat, a later one or one sent at
// the same moment, is answered with that chat, marked "repeated", where it is
// filed now. The key is bound to what the create asked for (its project, its
// model and its first message's client id), so the same key on a different
// create is refused (api.HostedCreateKeyReused) rather than answered with a
// chat the caller did not mean.
//
// Keys are the caller's own: the record is found by a hash of the caller
// (accessPrincipal) and the key, so nobody else's key can name a chat to them,
// and no key or person is kept in the clear. A key lasts seven days, and at
// most hostedCreateKeyMax are kept, oldest dropped first: long enough for any
// retry a window makes, short enough that the record stays small. A server
// with a store keeps them in one file beside its other records, so a restart
// keeps them; one without keeps them in memory.

const (
	hostedCreateKeyFile = "hosted-create-keys.json"
	hostedCreateKeyKeep = 7 * 24 * time.Hour
	hostedCreateKeyMax  = 4096
	hostedCreateKeyLong = 200

	hostedCreateKeyBad = "A start's key or message id is too long or has spaces."
)

// hostedCreateIntent is what one keyed create asked for.
type hostedCreateIntent struct {
	Project  string `json:"project,omitempty"`
	Model    string `json:"model,omitempty"`
	ClientID string `json:"client_id,omitempty"`
}

// hostedCreateKeyRow is the chat one key made.
type hostedCreateKeyRow struct {
	Chat   string             `json:"chat"`
	Intent hostedCreateIntent `json:"intent"`
	At     time.Time          `json:"at"`
}

// hostedCreateKeys holds every key's chat. Its lock is held across a whole
// keyed create, so two creates under one key never both make a chat.
type hostedCreateKeys struct {
	mu     sync.Mutex
	loaded bool
	rows   map[string]hostedCreateKeyRow
}

// hostedCreateKeySlot is where caller v's key is kept.
func hostedCreateKeySlot(v Viewer, key string) string {
	who := accessPrincipal(v)
	sum := sha256.Sum256([]byte(who.Kind + "\x00" + who.ID + "\x00" + factory.NormalizeHandle(v.Handle) + "\x00" + key))
	return hex.EncodeToString(sum[:])
}

// hostedCreateKeyWord is a key or client id as sent, or false when it cannot
// be one.
func hostedCreateKeyWord(raw string) (string, bool) {
	word := strings.TrimSpace(raw)
	if len(word) > hostedCreateKeyLong || strings.IndexFunc(word, func(c rune) bool { return c < 0x21 || c > 0x7e }) >= 0 {
		return "", false
	}
	return word, true
}

// path is the file the keys are kept in, "" without a store.
func (h *Handler) hostedCreateKeyPath() string {
	if st := h.config.Store; st != nil {
		return filepath.Join(st.Root(), hostedCreateKeyFile)
	}
	return ""
}

// loadLocked reads the kept keys the first time. A file that cannot be read
// starts empty and says so: a lost key costs at worst the second chat this
// guards against, never a refusal.
func (k *hostedCreateKeys) loadLocked(path string) {
	if k.loaded {
		return
	}
	k.loaded = true
	k.rows = map[string]hostedCreateKeyRow{}
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(raw, &k.rows)
	}
	if err != nil {
		log.Printf("hosted chats: the kept create keys could not be read: %v; starting with none", err)
		k.rows = map[string]hostedCreateKeyRow{}
	}
}

// pruneLocked drops keys past their seven days, then the oldest past the cap.
func (k *hostedCreateKeys) pruneLocked(now time.Time) {
	for slot, row := range k.rows {
		if now.Sub(row.At) >= hostedCreateKeyKeep {
			delete(k.rows, slot)
		}
	}
	if len(k.rows) <= hostedCreateKeyMax {
		return
	}
	slots := make([]string, 0, len(k.rows))
	for slot := range k.rows {
		slots = append(slots, slot)
	}
	slices.SortFunc(slots, func(a, b string) int { return k.rows[a].At.Compare(k.rows[b].At) })
	for _, slot := range slots[:len(slots)-hostedCreateKeyMax] {
		delete(k.rows, slot)
	}
}

// saveLocked writes the keys whole: a new file renamed over the old one.
func (k *hostedCreateKeys) saveLocked(path string) {
	if path == "" {
		return
	}
	raw, err := json.Marshal(k.rows)
	if err == nil {
		err = saveReplay(path+".tmp", raw)
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		log.Printf("hosted chats: the create keys could not be kept: %v", err)
	}
}

// hostedCreateRepeat answers a key's earlier chat as its create answered it,
// with its verbs and where it is filed now, and says true when it wrote the
// answer. False is a chat that is gone: the key is forgotten and a new chat
// is made.
//
// A REPEAT TELLS NO MORE THAN A READ OF THE CHAT. It asks the ordinary read's
// own rule (hostedReadRefused): a caller who may no longer view the chat, or
// one of the canvases it read, is refused as that read refuses them. The
// refusal is the answer and the key keeps its chat, so being refused never
// makes a second one.
func (h *Handler) hostedCreateRepeat(w http.ResponseWriter, r *http.Request, v Viewer, id string) bool {
	hs := h.config.Hosted.state
	st := h.config.Store
	var item Item
	project := ""
	if st != nil {
		row, found, err := st.Resource(store.SessionKind, id)
		if err != nil {
			h.failed(w, err)
			return true
		}
		if !found || !hostedRegistration(row) {
			return false
		}
		item = h.resourceItem(row, factory.OrgWorkstream{})
		if h.hostedReadRefused(w, v, id, hostedChatLookup{item: item, owner: row.Owner.ID}) {
			return true
		}
		if links := h.hostedProjectLinks(); links != nil {
			project = h.visibleHostedProject(v, links[id])
		}
	}
	status, header, data, err := hs.call(r.Context(), http.MethodGet, "/v1/sessions/"+id, v.Handle, nil)
	if h.hostedFailed(w, status, err) {
		return true
	}
	if status == http.StatusNotFound {
		return false
	}
	if status != http.StatusOK {
		hostedRelay(w, status, header, data)
		return true
	}
	answer := hostedWithID(data, id)
	if st != nil {
		answer = hostedWithVerbs(answer, hostedVerbsOn(v, item), project)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(answer, &fields) == nil && fields != nil {
		fields["repeated"] = json.RawMessage("true")
		if out, err := json.Marshal(fields); err == nil {
			answer = out
		}
	}
	hostedRelay(w, http.StatusOK, header, append(answer, '\n'))
	return true
}

// hostedCreateKeyRefused writes the refusal of a key that made another chat.
func (h *Handler) hostedCreateKeyRefused(w http.ResponseWriter) {
	h.fail(w, http.StatusConflict, api.HostedCreateKeyReused)
}
