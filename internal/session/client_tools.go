package session

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/exec/bare"
)

// Client tool limits are shared by the wire validator and the conversation door.
//
// ClientToolInstructionsMax is 8 KiB so an app can combine shared instructions
// with its own guidance without losing its tools when the declaration is refused.
// Four sets at the cap still add at most 32 KiB to a turn's prompt.
const (
	ClientToolMaxSets           = 4
	ClientToolMaxPerSet         = 32
	ClientToolMaxPerAgent       = 64
	ClientToolDescriptionMax    = 2048
	ClientToolSchemaMax         = 16 << 10
	ClientToolInstructionsMax   = 8192
	ClientToolErrorMax          = 4096
	ClientToolOutputMax         = 64 << 10
	ClientToolDefaultDeadlineMS = 30000
	ClientToolMinDeadlineMS     = 1000
	ClientToolMaxDeadlineMS     = 120000
)

// ClientToolDoor belongs to one conversation and one connected app.
type ClientToolDoor interface {
	// Snapshots are immutable, so an unchanged version costs no copying.
	ClientToolSets() (version uint64, sets []ClientToolSet)
	CallClientTool(context.Context, ClientToolCall) (ClientToolAnswer, error)
}

type ClientTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
	Category    ActionCategory  `json:"category"`
}

type ClientToolSet struct {
	ID           string       `json:"id"`
	Instructions string       `json:"instructions"`
	DeadlineMS   int          `json:"deadline_ms"`
	Tools        []ClientTool `json:"tools"`
}

var clientToolSetPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
var clientToolNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// ClientToolSetSizeError names the limit a set is over and by how much, or ""
// when it fits. THE REFUSAL SAYS THE SIZE IT SAW: an app whose set grew past a
// limit learns which one and by how many from the error alone, rather than from
// a live test that finds a conversation with none of its tools.
func ClientToolSetSizeError(tools, instructionBytes int) string {
	switch {
	case tools > ClientToolMaxPerSet:
		return fmt.Sprintf("a set allows at most %d tools; this one has %d", ClientToolMaxPerSet, tools)
	case instructionBytes > ClientToolInstructionsMax:
		return fmt.Sprintf("a set allows at most %d instruction bytes; this one has %d", ClientToolInstructionsMax, instructionBytes)
	}
	return ""
}

// ValidateClientToolSet checks declarations at a conversation's transport door.
func ValidateClientToolSet(set ClientToolSet) error {
	if !clientToolSetPattern.MatchString(set.ID) {
		return fmt.Errorf("a valid set id is required")
	}
	if err := ClientToolSetSizeError(len(set.Tools), len(set.Instructions)); err != "" {
		return fmt.Errorf("%s", err)
	}
	if set.DeadlineMS != 0 && (set.DeadlineMS < ClientToolMinDeadlineMS || set.DeadlineMS > ClientToolMaxDeadlineMS) {
		return fmt.Errorf("deadline_ms must be 0 or %d–%d", ClientToolMinDeadlineMS, ClientToolMaxDeadlineMS)
	}
	names := make(map[string]bool, len(set.Tools))
	for _, tool := range set.Tools {
		if !clientToolNamePattern.MatchString(tool.Name) || names[tool.Name] {
			return fmt.Errorf("invalid or duplicate tool name %q", tool.Name)
		}
		names[tool.Name] = true
		if len(tool.Description) == 0 || len(tool.Description) > ClientToolDescriptionMax {
			return fmt.Errorf("%s description must be 1–%d bytes", tool.Name, ClientToolDescriptionMax)
		}
		var object map[string]json.RawMessage
		if len(tool.InputSchema) > ClientToolSchemaMax || json.Unmarshal(tool.InputSchema, &object) != nil || object == nil {
			return fmt.Errorf("%s input_schema must be an object of at most %d bytes", tool.Name, ClientToolSchemaMax)
		}
		var kind string
		if json.Unmarshal(object["type"], &kind) != nil || kind != "object" {
			return fmt.Errorf("%s input_schema type must be object", tool.Name)
		}
		switch tool.Category {
		case ActionRead, ActionEdit, ActionCreate:
		default:
			return fmt.Errorf("%s category must be read, edit or create", tool.Name)
		}
	}
	return nil
}

type ClientToolCall struct {
	Set, Name, TurnCall string
	SourceMessage       string
	Args                json.RawMessage
	DeadlineMS          int
}

type ClientToolAnswer struct {
	Text    string
	IsError bool
}

// clientToolState is protected by armMu, along with the belt it describes.
type clientToolState struct {
	version uint64
	seen    bool
	sets    []ClientToolSet
	names   map[string]ActionCategory
	retired map[string]bool
	section string
}

func (c Config) clientToolSets() (uint64, []ClientToolSet) {
	if c.ClientTools == nil || c.InTask || c.Errand || c.promptProfile().chat() {
		return 0, nil
	}
	return c.ClientTools.ClientToolSets()
}

const clientToolHeading = "\n\n## Tools from the app: "
const clientToolSectionEnd = "\n<!-- End tools from the app. -->"

// engineOpening is the first paragraph of the engine's page
// (prompts/system.md): who the model is, under the engine's own name.
var engineOpening = firstParagraph(systemPromptSource)

// firstParagraph is the page's text before its first blank line, in the page's
// own bytes. A checkout with Windows line endings embeds prompts/system.md
// with CRLF, where the blank line is "\r\n\r\n" and a search for "\n\n" finds
// nothing, which made this package panic at start-up on Windows. The opening is
// the search text of a strings.Replace against that same page (withAppOpening
// and clientToolsWithoutSections), so it MUST stay byte for byte what the page
// holds and is never normalised to one line ending. Whichever blank line comes
// first ends it, and a page with none is all opening.
func firstParagraph(page string) string {
	end := len(page)
	for _, blank := range []string{"\n\n", "\r\n\r\n"} {
		if at := strings.Index(page, blank); at >= 0 && at < end {
			end = at
		}
	}
	return page[:end]
}

// appOpening takes the engine opening's place on a conversation that carries
// an app's tools. Such an app introduces the assistant to the person itself
// (the desktop's Afi brief does), and a page that opened as codeaf, a working
// colleague, would contradict that introduction before the model read it. The
// rest of the opening is kept: it is how the model works, under any name.
const appOpening = `This conversation belongs to an app that gives you its own tools and
instructions, at the end of this page. The app introduces you to the person:
your name, your voice and what you do for them. That introduction is who you
are here; where this page says codeaf it means the engine underneath, never a
name for you. Help the person think, make decisions, and turn requests into
useful results. Use their material and your tools to ground your answers. Keep
continuity while delegated work runs.

` + CauseMarkerRule

// CauseMarkerRule teaches the model to mark the sentence whose item caused
// what it did, so the app can show the result at the end of that sentence
// (internal/afiresult strips the marker before anyone reads the words).
const CauseMarkerRule = "When something you did was caused by an item you mention in a sentence (a mail, a calendar event, a Slack message, a job, an automation run), " +
	"end that sentence with [[cause: <kind>:<id>, …]] using the ids from your tools (mail:<message id>, calendar:<event id>, slack:<channel>/<ts>, job:<factory>/<number>, run:<automation id>/<run id>), e.g. [[cause: mail:18c2a]]. " +
	"One marker per sentence. Never write a marker for something you did not act on. When you add a task because of an item, pass cause with that id."

// withAppOpening opens page as an app conversation's page when sets is not
// empty, and leaves every other page byte for byte.
func withAppOpening(page string, sets []ClientToolSet) string {
	if len(sets) == 0 {
		return page
	}
	return strings.Replace(page, engineOpening, appOpening, 1)
}

func clientToolsSection(config Config) string {
	_, sets := config.clientToolSets()
	return clientToolsSectionOf(sets)
}

func clientToolsSectionOf(sets []ClientToolSet) string {
	var out strings.Builder
	for _, set := range sets {
		out.WriteString(clientToolHeading)
		out.WriteString(set.ID)
		out.WriteByte('\n')
		out.WriteString(set.Instructions)
		out.WriteString(clientToolSectionEnd)
	}
	return out.String()
}

// Child pages lose the app's instructions as well as the execution door.
func clientToolsWithoutSections(page string) string {
	// A child has none of the app's tools, so it opens as the engine again.
	page = strings.Replace(page, appOpening, engineOpening, 1)
	start := strings.Index(page, clientToolHeading)
	if start < 0 {
		return page
	}
	// All app sections form one tail. The last renderer-owned end also covers
	// delimiter text that an app may have included inside its instructions.
	end := strings.LastIndex(page, clientToolSectionEnd)
	if end < start {
		return page[:start]
	}
	return page[:start] + page[end+len(clientToolSectionEnd):]
}

// appendClientTools runs during construction and complete belt rebuilds.
func (a *Agent) appendClientTools(builtins []bare.Tool) []bare.Tool {
	a.armMu.Lock()
	defer a.armMu.Unlock()
	version, sets := a.config.clientToolSets()
	a.clientTools.version, a.clientTools.seen = version, true
	a.clientTools.sets = sets
	a.clientTools.section = clientToolsSectionOf(sets)
	return a.clientToolTailLocked(builtins, sets)
}

func (a *Agent) clientToolTailLocked(builtins []bare.Tool, sets []ClientToolSet) []bare.Tool {
	a.noteClientToolBuiltinsLocked(builtins)
	for name := range a.clientTools.names {
		if a.clientTools.retired == nil {
			a.clientTools.retired = make(map[string]bool)
		}
		a.clientTools.retired[name] = true
	}
	a.clientTools.names = nil
	if len(sets) == 0 {
		return builtins
	}
	tools := make([]bare.Tool, len(builtins), len(builtins)+ClientToolMaxPerAgent)
	copy(tools, builtins)
	held := make(map[string]bool, len(builtins))
	for _, tool := range builtins {
		held[tool.Name] = true
	}
	a.clientTools.names = make(map[string]ActionCategory)
	for _, set := range sets {
		for _, spec := range set.Tools {
			if held[spec.Name] {
				continue
			}
			held[spec.Name] = true
			a.clientTools.names[spec.Name] = spec.Category
			delete(a.clientTools.retired, spec.Name)
			tools = append(tools, a.clientTool(set, spec))
		}
	}
	return tools
}

func (a *Agent) noteClientToolBuiltinsLocked(builtins []bare.Tool) {
	observer, ok := a.config.ClientTools.(interface{ ClientToolBuiltins([]string) })
	if !ok {
		return
	}
	names := make([]string, 0, len(builtins))
	for _, tool := range builtins {
		names = append(names, tool.Name)
	}
	for _, tools := range a.shelf {
		for _, tool := range tools {
			names = append(names, tool.Name)
		}
	}
	observer.ClientToolBuiltins(names)
}

func (a *Agent) clientToolRetiredNotice(name string) (string, bool) {
	a.armMu.Lock()
	defer a.armMu.Unlock()
	if !a.clientTools.retired[name] {
		return "", false
	}
	return ClientToolUnavailable(name).Text, true
}

func ClientToolUnavailable(name string) ClientToolAnswer {
	return ClientToolAnswer{Text: fmt.Sprintf("client_unavailable: the app that provides %s is not connected; nothing was done.", name), IsError: true}
}

// BoundClientToolOutput reuses the engine's rune-safe cut and spells the loss plainly.
func BoundClientToolOutput(text string) string {
	bounded := capBytes(text, ClientToolOutputMax)
	if len(text) <= ClientToolOutputMax {
		return bounded
	}
	cut := strings.LastIndex(bounded, "… (")
	return bounded[:cut] + fmt.Sprintf("\n[cut: %d bytes dropped]", len(text)-cut)
}

func (a *Agent) clientTool(set ClientToolSet, spec ClientTool) bare.Tool {
	return bare.Tool{Name: spec.Name, Description: spec.Description, Schema: spec.InputSchema,
		Execute: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
			var object map[string]json.RawMessage
			data := bytes.TrimSpace(args)
			if len(data) == 0 || data[0] != '{' || !json.Valid(data) || decodeToolArguments(data, &object) != nil || object == nil {
				return rejectToolArguments(ctx, invalidArgumentsPrefix+"expected a JSON object"), true, nil
			}
			call := func(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
				answer, err := a.config.ClientTools.CallClientTool(ctx, ClientToolCall{
					Set: set.ID, Name: name, Args: args, TurnCall: callIDFrom(ctx), DeadlineMS: set.DeadlineMS,
					SourceMessage: turnOriginFrom(ctx).answers,
				})
				if err != nil {
					return err.Error(), true, nil
				}
				return answer.Text, answer.IsError, nil
			}
			// A guard may stand around an app's tool: it calls the app through
			// the same door ([Agent.clientToolGuard]).
			if guard := a.clientToolGuard(set, spec.Name); guard != nil {
				return guard(ctx, spec.Name, args, call)
			}
			return call(ctx, spec.Name, args)
		},
	}
}

// A boundary swaps fresh arrays; existing requests can keep walking their snapshot.
func (a *Agent) clientToolsBoundary() {
	if a.config.ClientTools == nil {
		return
	}
	version, sets := a.config.clientToolSets()
	a.armMu.Lock()
	if a.clientTools.seen && version == a.clientTools.version {
		a.armMu.Unlock()
		return
	}
	section := clientToolsSectionOf(sets)
	changed := section != a.clientTools.section
	builtins, definitions, err := a.clientToolBuiltinsLocked(0)
	if err != nil {
		a.armMu.Unlock()
		return
	}
	a.tools = a.clientToolTailLocked(builtins, sets)
	tail, _ := toolDefinitions(a.tools[len(builtins):])
	a.definitions = append(definitions, tail...)
	a.clientTools.version, a.clientTools.seen = version, true
	a.clientTools.sets, a.clientTools.section = sets, section
	a.armMu.Unlock()
	if changed {
		a.mu.Lock()
		a.rerenderSystemLocked(time.Now())
		a.mu.Unlock()
	}
}

func (a *Agent) clientToolBuiltinsLocked(room int) ([]bare.Tool, []ai.ToolDefinition, error) {
	cache := a.definitions
	if len(cache) < len(a.tools) {
		// Lightweight callers may have no cache, or only a previously armed family's definitions.
		var err error
		cache, err = toolDefinitions(a.tools)
		if err != nil {
			return nil, nil, err
		}
	}
	tools := make([]bare.Tool, 0, len(a.tools)+room)
	definitions := make([]ai.ToolDefinition, 0, len(a.tools)+room)
	for i, tool := range a.tools {
		if _, client := a.clientTools.names[tool.Name]; client {
			continue
		}
		tools = append(tools, tool)
		definitions = append(definitions, cache[i])
	}
	return tools, definitions, nil
}

func (a *Agent) withoutClientToolsLocked(tools []bare.Tool) []bare.Tool {
	if len(a.clientTools.names) == 0 {
		return tools
	}
	builtins := make([]bare.Tool, 0, len(tools))
	for _, tool := range tools {
		if _, client := a.clientTools.names[tool.Name]; !client {
			builtins = append(builtins, tool)
		}
	}
	return builtins
}

// ActionCategoryForTool resolves this conversation's declaration before the static floor.
func (a *Agent) ActionCategoryForTool(name string) ActionCategory {
	a.armMu.Lock()
	category, ok := a.clientTools.names[name]
	a.armMu.Unlock()
	if ok {
		return category
	}
	return ActionCategoryForTool(name)
}

func (a *Agent) clientToolCategory(name string) (ActionCategory, bool) {
	a.armMu.Lock()
	defer a.armMu.Unlock()
	category, ok := a.clientTools.names[name]
	return category, ok
}

func (a *Agent) clientToolEvent(event Event) Event {
	if category, ok := a.clientToolCategory(event.Tool); ok {
		event.Category = category
	}
	return event
}

func toolEventCategory(event Event) ActionCategory {
	if event.Category != "" {
		return event.Category
	}
	return ActionCategoryForTool(event.Tool)
}

// ClientToolBuiltinNames includes the live belt and deferred tools for collision checks.
func (a *Agent) ClientToolBuiltinNames() []string {
	a.armMu.Lock()
	defer a.armMu.Unlock()
	var names []string
	for _, tool := range a.tools {
		if _, client := a.clientTools.names[tool.Name]; !client {
			names = append(names, tool.Name)
		}
	}
	for _, tools := range a.shelf {
		for _, tool := range tools {
			names = append(names, tool.Name)
		}
	}
	return names
}

// clientSetServes is whether set registers the tool name.
func clientSetServes(set ClientToolSet, name string) bool {
	for _, t := range set.Tools {
		if t.Name == name {
			return true
		}
	}
	return false
}
