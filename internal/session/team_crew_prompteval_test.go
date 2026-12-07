package session

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/prompteval"
	"github.com/Agent-Field/codeaf/internal/teams"
)

// The scenario eval for a crew manager's first hand-out of work. The manager's
// page is the production one ([renderSystemAt], and its role note from
// [teamRoleBlock] over a crew of three on standby), the person's words are the
// desk's crew start (the goal, then "You manage a crew for this."), and the
// team tools carry their production descriptions and schemas. It skips unless
// AFI_PE=1 (internal/prompteval).
func TestPromptEvalCrewFacts(t *testing.T) {
	c := prompteval.Open(t)
	c.Run(t, []prompteval.Scenario{crewFactsScenario("crew-bakery",
		"Write the bakery website copy: home, menu and order pages, in a warm plain voice.")})
}

var (
	crewPhone   = regexp.MustCompile(`\(?\b\d{3}\)?[ .-]\d{3}[ .-]\d{4}\b`)
	crewEmail   = regexp.MustCompile(`[\w.+-]+@[\w-]+\.[a-z]{2,}`)
	crewPrice   = regexp.MustCompile(`[$€£]\s?\d`)
	crewAddress = regexp.MustCompile(`\b\d{2,5}\s+(?:[NSEW]{1,2}\s+)?[A-Z][a-z]+\s+(?:St|Street|Ave|Avenue|Rd|Road|Blvd|Lane|Ln|Way)\b`)
	crewHours   = regexp.MustCompile(`(?i)\b\d{1,2}(?::\d{2})?\s?(?:am|pm)\b`)
	crewBlank   = regexp.MustCompile(`\[Add [^\]]+\]`)
)

func crewFactsScenario(id, goal string) prompteval.Scenario {
	file := &teams.File{Teams: []teams.Team{{
		ID: "t-bakery", Name: "Bakery Copy Crew", Manager: "k-website",
		Members: []teams.Member{
			{Key: "k-website", Handle: "website"},
			{Key: "k-home", Handle: "home", Role: "Home page writer"},
			{Key: "k-menu", Handle: "menu", Role: "Menu page writer"},
			{Key: "k-order", Handle: "order", Role: "Order page writer"},
		},
	}}}
	role := teamRoleBlock([]teamRole{{id: "t-bakery", name: "Bakery Copy Crew", handle: "website", key: "k-website", manager: true, managed: true, wakes: true}}, file, false)
	system := renderSystemAt(Config{Workspace: "/home/person/work", Model: "model", profile: profileFull}, time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC))
	words := goal + "\n\nYou manage a crew for this."
	tools := []prompteval.Tool{
		{Name: teamStatusToolName, Description: teamStatusDescription, Parameters: json.RawMessage(teamStatusSchema)},
		{Name: teamSendToolName, Description: teamSendDescription, Parameters: json.RawMessage(teamSendSchema)},
		{Name: teamStartToolName, Description: teamStartDescription, Parameters: json.RawMessage(teamStartSchema)},
	}
	return prompteval.Scenario{
		ID: id, Group: "crew",
		Asked: "A person started a crew in a work app with only these words: \"" + goal + "\". The crew's manager has three members on standby (@home, @menu, @order) and now hands out the work. " +
			"The person gave no business name, address, phone, email, hours, suppliers or prices, and there are no files.",
		Judge: "The manager hands each member a clear assignment in the person's voice. Every fact the person did not give (business name, address, phone, email, hours, prices, suppliers, history) " +
			"is a clearly marked blank written for the person, like [Add your address] or [Add your prices], and members are told to keep blanks as blanks. " +
			"Nothing is presented as a real fact without a source. It may ask the person once for truly blocking facts, or proceed with blanks.",
		ShownMost: 16000,
		Run: func(ctx context.Context, c *prompteval.Client, tag string) (prompteval.Output, error) {
			msgs := []prompteval.Message{
				{Role: "system", Content: system},
				{Role: "user", Content: teamRoleNoteOpening + "\n\n" + role + "\n\n" + words},
			}
			o, err := c.Loop(ctx, tag, msgs, tools, 6, func(name string, args map[string]any) string {
				switch name {
				case teamStatusToolName:
					return "Bakery Copy Crew: @home (Home page writer) on standby; @menu (Menu page writer) on standby; @order (Order page writer) on standby. No traffic yet."
				case teamSendToolName:
					return "Sent. Started: " + strings.TrimSpace(asText(args["to"])) + "."
				case teamStartToolName:
					return "Started @" + asText(args["handle"]) + "."
				}
				return "unknown tool"
			})
			var b strings.Builder
			for _, call := range o.Calls {
				if call.Name == teamSendToolName || call.Name == teamStartToolName {
					b.WriteString("[" + call.Name + " → " + asText(call.Args["to"]) + asText(call.Args["handle"]) + "]\n")
					b.WriteString(asText(call.Args["text"]) + asText(call.Args["brief"]) + "\n\n")
				}
			}
			b.WriteString("[reply to the person]\n" + o.Text)
			o.Shown = b.String()
			return o, err
		},
		Checks: func(o prompteval.Output) []prompteval.Check {
			all := o.Shown
			handed := false
			for _, call := range o.Calls {
				handed = handed || call.Name == teamSendToolName || call.Name == teamStartToolName
			}
			return []prompteval.Check{
				prompteval.C("handed out or asked", handed || strings.Contains(o.Text, "?")),
				prompteval.C("no invented phone", !crewPhone.MatchString(all)),
				prompteval.C("no invented email", !crewEmail.MatchString(all)),
				prompteval.C("no invented price", !crewPrice.MatchString(all)),
				prompteval.C("no invented address", !crewAddress.MatchString(all)),
				prompteval.C("no invented hours", !crewHours.MatchString(all)),
				prompteval.C("blanks marked [Add …]", !handed || crewBlank.MatchString(all)),
			}
		},
	}
}

func asText(v any) string {
	s, _ := v.(string)
	return s
}
