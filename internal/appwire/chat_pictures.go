package appwire

import (
	"strings"
	"time"
)

const (
	FeatureChatPictureTaskAttribution = "pictures.task_attribution"
	FeatureChatPictures               = "pictures.chat_quote"
	MethodChatPictureAsk              = "pictures.chat_ask"

	ChatPictureAccepted = "accepted"
	ChatPictureFinished = "finished"
	ChatPictureFailed   = "failed"
	ChatPictureUnknown  = "unknown"
)

type ChatPictureQuoteParams struct {
	TaskID     string   `json:"task_id,omitempty"`
	StepID     string   `json:"step_id,omitempty"`
	Agent      string   `json:"agent"`
	Prompt     string   `json:"prompt"`
	Model      *string  `json:"model"`
	Style      *string  `json:"style"`
	Aspect     string   `json:"aspect"`
	Size       string   `json:"size"`
	Variants   int      `json:"variants"`
	References []string `json:"reference_attachment_ids"`
}

type ChatPictureQuote struct {
	ID           string    `json:"quote_id"`
	Model        string    `json:"model"`
	Provider     string    `json:"provider,omitempty"`
	EstimatedUSD *float64  `json:"estimated_usd"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type ChatPictureAskParams struct {
	Agent    string `json:"agent"`
	QuoteID  string `json:"quote_id"`
	ClientID string `json:"client_id"`
}

type ChatPictureAskResult struct {
	RequestID string `json:"request_id"`
	EntryID   string `json:"entry_id"`
}

type ChatPictureReceipt struct {
	TaskID            string   `json:"task_id,omitempty"`
	StepID            string   `json:"step_id,omitempty"`
	RequestID         string   `json:"request_id"`
	Model             string   `json:"model"`
	Provider          string   `json:"provider"`
	State             string   `json:"state"`
	EstimatedUSD      float64  `json:"estimated_usd"`
	ActualUSD         *float64 `json:"actual_usd,omitempty"`
	OverrunCeilingUSD *float64 `json:"overrun_ceiling_usd,omitempty"`
}

type chatPictures interface {
	QuoteChatPicture(ChatPictureQuoteParams) (ChatPictureQuote, error)
	AskChatPicture(ChatPictureAskParams) (ChatPictureAskResult, error)
}

func init() {
	methods[FeatureChatPictures] = typed(func(e Engine, p ChatPictureQuoteParams) (*ChatPictureQuote, error) {
		renderer, ok := e.(chatPictures)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not quote chat pictures")
		}
		if !chatPictureToken(p.Agent) || strings.TrimSpace(p.Prompt) == "" || len(p.Prompt) > 16000 ||
			p.Variants < 1 || p.Variants > 4 || len(p.Aspect) > 64 || len(p.Size) > 64 || len(p.References) > 4 ||
			(p.Style != nil && !chatPictureToken(*p.Style)) || (p.Model != nil && !chatPictureToken(*p.Model)) {
			return nil, Errorf(CodeBadParams, "choose a chat, a prompt and one to four picture variants")
		}
		if (p.TaskID != "" || p.StepID != "") && (!chatPictureToken(p.TaskID) || !chatPictureToken(p.StepID)) {
			return nil, Errorf(CodeBadParams, "task_id and step_id must be supplied together")
		}
		seen := make(map[string]bool, len(p.References))
		for _, id := range p.References {
			if !chatPictureToken(id) || seen[id] {
				return nil, Errorf(CodeBadParams, "reference attachment ids must be distinct and nonempty")
			}
			seen[id] = true
		}
		out, err := renderer.QuoteChatPicture(p)
		return &out, err
	})
	methods[MethodChatPictureAsk] = typed(func(e Engine, p ChatPictureAskParams) (*ChatPictureAskResult, error) {
		renderer, ok := e.(chatPictures)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not send chat pictures")
		}
		if !chatPictureToken(p.Agent) || !chatPictureToken(p.QuoteID) || !chatPictureToken(p.ClientID) {
			return nil, Errorf(CodeBadParams, "agent, quote_id and client_id are required")
		}
		out, err := renderer.AskChatPicture(p)
		return &out, err
	})
}

func chatPictureToken(s string) bool {
	return s != "" && len(s) <= 256 && strings.TrimSpace(s) == s
}
