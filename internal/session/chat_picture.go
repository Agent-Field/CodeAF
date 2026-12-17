package session

import (
	"context"
	"errors"
	"io"
	"math"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/provider"
)

var chatPictureDay = newCheckedLedgerSpendDay(spentTodayOnLedgerChecked, time.Now)

// ChatPictureModel resolves the same image route as the conversation's belt.
func (a *Agent) ChatPictureModel(word string) (string, error) {
	if a.config.Media == nil {
		return "", errors.New("image generation is unavailable in this chat")
	}
	if admit := a.config.MediaAdmission; admit != nil {
		route := admit(modalityImage, word)
		if route.Model == "" {
			if route.Message != "" {
				return "", errors.New(route.Message)
			}
			return "", errors.New("choose a compatible image model")
		}
		return route.Model, nil
	}
	var fallback string
	if a.config.MediaModel != nil {
		fallback = a.config.MediaModel(modalityImage)
	}
	model, refusal := mediaPickWith(a.config.MediaPick, modalityImage, word, fallback)
	if refusal != "" {
		return "", errors.New(refusal)
	}
	if model == "" {
		return "", errors.New("choose a compatible image model")
	}
	return model, nil
}

type ChatPictureResult struct {
	Files     []MediaFact
	ActualUSD *float64
	Failed    bool
}

// AdmitChatPicture reserves the quoted amount before the app records acceptance.
// The returned release also covers failure to write that acceptance.
func (a *Agent) AdmitChatPicture(model string, estimate float64) (func(*float64), error) {
	if err := a.googleMediaRefusal(model); err != nil {
		return nil, err
	}
	if err := a.CheckWork(); err != nil {
		return nil, err
	}
	if a.config.Media == nil || a.imageAttemptDoor() == nil || math.IsNaN(estimate) || math.IsInf(estimate, 0) || estimate < 0 {
		return nil, errors.New("the image route or price is unavailable")
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.railBlockLocked(); err != nil {
		return nil, err
	}
	if limit := a.spendRailUSD(); limit > 0 && a.usage.CostUSD+estimate > limit {
		return nil, errors.New("the image estimate exceeds the remaining conversation limit")
	}
	// A job's existing budget door exposes a stop line, not an exact remaining
	// reservation. Sending outside its turn would bypass that authority.
	if a.jobBudgetOf() != nil {
		return nil, errors.New("pictures cannot be sent outside a Factory job turn")
	}
	var cap float64
	if !a.config.SpendPreauthorized {
		var err error
		cap, err = a.dailyCeiling()
		if err != nil {
			return nil, err
		}
	}
	held, ok, err := chatPictureDay.holdChecked(model, estimate, cap)
	if err != nil {
		return nil, errors.New(spendAccountingUnread)
	}
	if !ok {
		return nil, errors.New("the image estimate exceeds the remaining daily limit")
	}
	return func(actual *float64) {
		var usd float64
		if actual != nil {
			usd = *actual
		}
		chatPictureDay.settle(model, held, usd)
	}, nil
}

// RenderChatPicture uses the existing render ledger and artifact index.
type ChatPictureRender struct {
	ID, Model, Endpoint string
	TaskID, StepID      string
	Args                GenerateImageArgs
	References          []provider.ImageReference
	ChatLimit           provider.ChatImageLimit
}

func (a *Agent) RenderChatPicture(ctx context.Context, p ChatPictureRender) ChatPictureResult {
	var out ChatPictureResult
	if a.config.Media == nil || a.CheckWork() != nil || a.googleMediaRefusal(p.Model) != nil {
		out.Failed = true
		return out
	}
	ctx = withCallID(ctx, p.ID)
	if a.hasGoogleData() {
		ctx = provider.WithGoogleData(ctx)
	}
	_, out.Failed = GenerateImage(ctx, ImageGen{
		Client: a.config.Media, DefaultModel: p.Model, maker: p.Endpoint, references: p.References, chatLimit: p.ChatLimit,
		Workspace: a.config.Workspace, Directory: ImagesDir(a.config.Place, a.config.Workspace),
		attempt: a.beginImageAttempt,
		Account: func(model string, usage *ai.Usage) {
			a.accountImageRung(model, usage)
			if usage != nil {
				out.ActualUSD = usage.Cost
			}
		},
		RecordMedia: func(path, prompt string, fact MediaFact) {
			fact = fact.WithMade(madeBy(ctx, nil))
			fact.TaskID, fact.StepID = p.TaskID, p.StepID
			a.recordImageMedia(path, prompt, fact)
			out.Files = append(out.Files, fact)
		},
	}, p.Args)
	return out
}

// ReadChatPictureInput reads one already authorized attachment without blocking
// on special files or following a replacement symlink.
func ReadChatPictureInput(path string, limit int64) ([]byte, error) {
	f, err := openRegularNoFollow(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("the picture input exceeds its size limit")
	}
	return data, nil
}
