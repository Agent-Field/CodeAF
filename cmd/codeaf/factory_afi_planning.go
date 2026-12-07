package main

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/provider"
)

const (
	afiPlanningSystem = "You are Afi, writing a plan the person asked for in their organization's chat; they decide what to do with it. " +
		"Write a numbered plan of the fewest steps that gets the request done, each step one concrete action with who or what does it and what it produces. " +
		"Use the facts in the request; when a step rests on something it does not say, mark it as an assumption in a few words. " +
		"Nothing has been done yet: write each step as something to do, never as done. Start with the plan, with no preamble."
	afiPlanningOutput = 4096
)

// The input ceiling allows one token per UTF-8 byte plus the router's
// framing and the optional tone and length instructions.
func afiPlanningCost(text string, prompt, completion float64) float64 {
	return float64(2048+len(afiPlanningSystem)+len(text))*prompt + afiPlanningOutput*completion
}

func factoryAfiPlanningEstimate(profile string) func(context.Context, string, string, string) (float64, error) {
	return func(ctx context.Context, key, model, text string) (float64, error) {
		if factoryWorkstreamAgentBaseURL() != config.DefaultBaseURL {
			return 0, errors.New("planning requires the OpenRouter price ceiling")
		}
		row, err := factoryPricedTextModel(ctx, profile, key, model)
		if err != nil {
			return 0, err
		}
		return afiPlanningCost(text, row.PromptPrice, row.CompletionPrice), nil
	}
}

func factoryAfiPlanning(ctx context.Context, profile string, turn serve.AgentTurn) (string, string, float64, error) {
	_, checkScope, err := factoryProjectSourceGuard(ctx, turn)
	if err != nil {
		return "", "", 0, err
	}
	if factoryWorkstreamAgentBaseURL() != config.DefaultBaseURL {
		return "", "", 0, errors.New("planning requires the OpenRouter price ceiling")
	}
	row, err := factoryPricedTextModel(ctx, profile, turn.Key, turn.Planning.Model)
	if err != nil {
		return "", "", 0, errors.New("the planning model price or route changed")
	}
	// The reserved quote is spent only on the model it priced and within the
	// ceiling it was approved under: a pin or price that moved since then
	// needs a new quote, never the pin's row in its place ([factoryHoldQuote]).
	if row.ID != turn.Planning.Model {
		return "", "", 0, errQuoteModelMoved
	}
	if afiPlanningCost(turn.Text, row.PromptPrice, row.CompletionPrice) > turn.Planning.USD {
		return "", "", 0, errQuoteRateMoved
	}
	system := afiPlanningSystem
	switch turn.Preferences.Tone {
	case "direct":
		system += " Use a direct tone."
	case "warm":
		system += " Use a warm tone."
	}
	switch turn.Preferences.BriefLength {
	case "short":
		system += " Keep the plan short."
	case "detailed":
		system += " Include more detail in the plan."
	}
	settings := config.Config{APIKey: turn.Key, BaseURL: config.DefaultBaseURL}
	cfg := settings.ClientConfig(row.ID)
	previousGate := cfg.RouteGate
	cfg.RouteGate = func(ctx context.Context, model, tag string) error {
		if !time.Now().Before(turn.Planning.Expires) {
			return errors.New("the planning quote expired")
		}
		if checkScope != nil {
			if err := checkScope(ctx); err != nil {
				return err
			}
		}
		if previousGate != nil {
			return previousGate(ctx, model, tag)
		}
		return nil
	}
	ctx = provider.WithCallTag(provider.WithRole(ctx, lane.RoleTalk), "afi_planning")
	reply, sent, err := provider.CompleteQuotedText(ctx, cfg, []ai.Message{
		judgeMessage("system", system),
		judgeMessage("user", turn.Text),
	}, provider.QuotedTextLimit{
		PromptUSD: row.PromptPrice, CompletionUSD: row.CompletionPrice, OutputTokens: afiPlanningOutput,
	})
	if err != nil {
		if sent {
			return "", "", turn.Planning.USD, errors.New("the planning provider did not confirm the result")
		}
		return "", "", 0, err
	}
	if reply == nil || reply.Usage == nil || reply.Usage.Cost == nil ||
		math.IsNaN(*reply.Usage.Cost) || math.IsInf(*reply.Usage.Cost, 0) || *reply.Usage.Cost < 0 {
		return "", "", turn.Planning.USD, errors.New("the planning provider did not confirm its cost")
	}
	usd := *reply.Usage.Cost
	prose := strings.TrimSpace(reply.Text())
	if usd > turn.Planning.USD || reply.Model == "" || prose == "" {
		return "", reply.Model, usd, errors.New("the planning provider did not fulfill the quote")
	}
	return prose, reply.Model, usd, nil
}

func factoryAfiPlanningTurn(ctx context.Context, profile string, turn serve.AgentTurn) (serve.AgentTurnEnd, error) {
	prose, _, usd, err := factoryAfiPlanning(ctx, profile, turn)
	if err == nil {
		turn.Step(api.AgentEntryAgent, prose, "", false)
	}
	return serve.AgentTurnEnd{USD: usd}, err
}
