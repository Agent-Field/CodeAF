package appwire

import (
	"math"
	"strings"
	"time"
)

// FeatureChatsStart advertises starting a chat on a paired computer.
const FeatureChatsStart = "chats.start"

// ChatStartParams quotes the first turn with approval omitted. Send the same
// destination, model, text, folder and attachments with the returned approval to start the chat.
type ChatStartParams struct {
	Destination string `json:"destination"`
	Text        string `json:"text"`
	Model       string `json:"model"`
	// Folder is resolved on the destination. Attachment paths are picked on
	// the origin and file bytes are transferred with the request.
	Folder      string         `json:"folder,omitempty"`
	Attachments []AttachSource `json:"attachments,omitempty"`
	Approval    string         `json:"approval,omitempty"`
}

func (p *ChatStartParams) UnmarshalJSON(raw []byte) error {
	type plain ChatStartParams
	return decodeStrict("chats.start", raw, (*plain)(p))
}

// ChatStartEstimate is the destination's estimate for one model exchange.
type ChatStartEstimate struct {
	USD       float64   `json:"usd"`
	Approval  string    `json:"approval"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ChatStartResult carries the quote or the chat's cell ID once its holder
// has published it. Read chats.list for the holder and current lease.
type ChatStartResult struct {
	Estimate *ChatStartEstimate `json:"estimate,omitempty"`
	Cell     string             `json:"cell,omitempty"`
}

type ChatsStarter interface {
	ChatsStartOffered() bool
	StartChat(ChatStartParams) (ChatStartResult, error)
}

const ChatStartTextMax = 8 << 10

// CheckChatStart checks the same request on the originating engine and holder.
func CheckChatStart(p ChatStartParams) error {
	for _, field := range []struct{ name, value string }{
		{"destination", p.Destination}, {"text", p.Text}, {"model", p.Model},
	} {
		if _, err := required(field.name, field.value); err != nil {
			return err
		}
	}
	if strings.TrimSpace(p.Destination) != p.Destination || len(p.Destination) > 128 ||
		len(p.Text) > ChatStartTextMax || len(p.Model) > 256 || len(p.Approval) > 64 {
		return Errorf(CodeBadParams, "invalid chat start destination, message, model or approval")
	}
	if len(p.Folder) > CheckoutPathMax || strings.ContainsRune(p.Folder, 0) {
		return Errorf(CodeBadParams, "invalid destination folder")
	}
	return CheckAttachSources(p.Attachments)
}

// EstimateChatStartUSD prices one first exchange from the model catalog.
// Input includes the system prompt, tools, and destination context. Output is budgeted at 2k
// tokens. The result estimates the first exchange, not a whole conversation.
func EstimateChatStartUSD(model Model, text string, contextBytes int) (float64, error) {
	if model.PriceInPerM == nil || model.PriceOutPerM == nil {
		return 0, Errorf(CodeConflict, "the destination cannot estimate this model's price")
	}
	usd := (*model.PriceInPerM*(8000+float64(len(strings.TrimSpace(text)))/4+float64(contextBytes)) + *model.PriceOutPerM*2000) / 1e6
	if usd < 0 || math.IsNaN(usd) || math.IsInf(usd, 0) {
		return 0, Errorf(CodeConflict, "the destination cannot estimate this model's price")
	}
	return usd, nil
}

func init() {
	methods["chats.start"] = typed(func(e Engine, p ChatStartParams) (*ChatStartResult, error) {
		if err := CheckChatStart(p); err != nil {
			return nil, err
		}
		d, ok := e.(ChatsStarter)
		if !ok || !d.ChatsStartOffered() {
			return nil, Errorf(CodeUnknownMethod, "this engine does not start chats on other computers")
		}
		got, err := d.StartChat(p)
		return &got, err
	})
	// The UI uses the same route and approval flow for a remembered destination.
	methods["chats.create"] = methods["chats.start"]
}
