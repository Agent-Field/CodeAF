package pipeline

import (
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"gopkg.in/yaml.v3"
)

// Parse reads a repository's pipeline file. A syntax error is the error, and
// the file answered is [Defaults]: a file that cannot be read does not take
// the floor down with it. Other problems and spelling suggestions are
// reported with the file that did load.
func Parse(text string) (File, error) {
	f, err := parse(text, true)
	if err != nil {
		d := Defaults()
		d.Text = text
		d.Problems = []Problem{{Where: RepoFile, Why: err.Error()}}
		return d, err
	}
	f.Text = text
	return f, nil
}

// ParsePersonal reads ~/.codeaf/factory.yaml. Omitted keys are no opinion,
// not the defaults, so [Merge] can tell a tighter cap from a file that never
// mentioned one.
func ParsePersonal(text string) (File, error) {
	f, err := parse(text, false)
	if err != nil {
		return f, err
	}
	f.Text = text
	return f, nil
}

func parse(text string, defaults bool) (File, error) {
	root, err := decodeRoot(text)
	if err != nil {
		return File{}, err
	}
	d := readDoc(root)
	return d.file(defaults), nil
}

func decodeRoot(text string) (*yaml.Node, error) {
	text = strings.TrimPrefix(text, "\uFEFF")
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	dec := yaml.NewDecoder(strings.NewReader(text))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, errors.New("factory.yaml is one document")
		}
		return nil, err
	}
	if doc.Kind == yaml.DocumentNode {
		if len(doc.Content) == 0 {
			return nil, nil
		}
		doc = *doc.Content[0]
	}
	if doc.Tag == "!!null" || doc.Kind == 0 {
		return nil, nil
	}
	if doc.Kind != yaml.MappingNode {
		return nil, errors.New("factory.yaml is a map of start, size, pipeline, steps, fixed, rules and merge")
	}
	return &doc, nil
}

type draft struct {
	defaultBudget float64
	problems      []Problem
	set           presence

	labels   []string
	maxSize  string
	maxCost  float64
	never    []string
	askFirst []string
	prLines  [2]int
	issue    string
	pipeline map[factory.Kind][]string
	steps    map[string]Step
	fixed    []string
	rules    []string
	adapt    factory.AdaptMode
	adaptBy  map[factory.Kind]factory.AdaptMode
	merge    factory.MergePolicy
	about    map[factory.Kind]string
}

func readDoc(root *yaml.Node) draft {
	var d draft
	d.pipeline = map[factory.Kind][]string{}
	d.steps = map[string]Step{}
	d.set.pipeline = map[factory.Kind]bool{}
	if root == nil {
		return d
	}
	pairs, probs := mapping(root)
	d.problems = append(d.problems, probs...)
	for _, p := range pairs {
		switch p.name {
		case "default_budget":
			v, err := floatOf(p.val)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
				d.problems = append(d.problems, Problem{Line: p.line, Where: p.name, Why: "budget must be a positive number of dollars"})
			} else {
				d.defaultBudget = v
				d.set.defaultBudget = true
			}
		case "start":
			d.readStart(p.val)
		case "size":
			d.readSize(p.val)
		case "pipeline":
			d.readPipeline(p.val)
		case "steps":
			d.readSteps(p.val)
		case "fixed":
			names, ps, ok := nameList(p.val)
			d.problems = append(d.problems, tag("fixed", ps)...)
			if ok {
				d.fixed = names
				d.set.fixed = true
			}
		case "merge":
			d.readMerge(p.val)
		case "adapt":
			if p.val.Kind == yaml.MappingNode {
				d.readAdaptKinds(p.val)
				continue
			}
			s, ok := scalar(p.val)
			word, good := stepWord(s, factory.AdaptWords)
			if !ok || !good {
				d.problems = append(d.problems, Problem{Line: p.line, Where: "adapt", Why: "adapt is adapt, ask or fixed"})
				continue
			}
			d.adapt = factory.AdaptMode(word)
			d.set.adapt = true
		case "rules":
			rules, ps, ok := stringList(p.val)
			d.problems = append(d.problems, tag("rules", ps)...)
			if ok {
				d.rules = dedupeFold(rules)
				d.set.rules = true
			}
		case "about":
			d.readAbout(p.val)
		default:
			d.problems = append(d.problems, Problem{Line: p.line, Where: p.name, Why: "not a key factory.yaml reads"})
		}
	}
	return d
}

func (d *draft) readStart(n *yaml.Node) {
	pairs, probs := mapping(n)
	d.problems = append(d.problems, tag("start", probs)...)
	if n.Kind != yaml.MappingNode {
		return
	}
	for _, p := range pairs {
		switch p.name {
		case "labels":
			names, ps, ok := stringList(p.val)
			d.problems = append(d.problems, tag("start.labels", ps)...)
			if ok {
				d.labels = dedupeFold(names)
				d.set.labels = true
			}
		case "max_size":
			s, ok := scalar(p.val)
			size, good := normSize(s)
			if !ok || !good {
				d.problems = append(d.problems, Problem{Line: p.line, Where: "start.max_size", Why: "size is S, M or L"})
				continue
			}
			d.maxSize = size
			d.set.maxSize = true
		case "max_cost":
			v, err := floatOf(p.val)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
				d.problems = append(d.problems, Problem{Line: p.line, Where: "start.max_cost", Why: "cost is a number of dollars, zero or more"})
				continue
			}
			d.maxCost = v
			d.set.maxCost = true
		case "never":
			globs, ps, ok := stringList(p.val)
			d.problems = append(d.problems, tag("start.never", ps)...)
			if ok {
				d.never = dedupe(globs)
				d.set.never = true
			}
		case "ask_first":
			lines, ps, ok := stringList(p.val)
			d.problems = append(d.problems, tag("start.ask_first", ps)...)
			if ok {
				d.askFirst = dedupeFold(lines)
				d.set.askFirst = true
			}
		default:
			d.problems = append(d.problems, Problem{Line: p.line, Where: "start." + p.name, Why: "not a start key"})
		}
	}
}

// readMerge reads `merge: {auto, method}`. auto is on or off (true and false
// read the same); method is merge, squash or rebase, and omitted lets the
// forge's repository settings choose.
// readAdaptKinds reads `adapt:` written as a map, one word per pipeline. A
// kind it does not name is adapt, so a pair that says adapt is no pair. Any
// pair that does not read is a problem and nothing of the map is kept: a
// reader that half-read it would let a plan reshape what the file holds.
func (d *draft) readAdaptKinds(n *yaml.Node) {
	pairs, probs := mapping(n)
	d.problems = append(d.problems, tag("adapt", probs)...)
	by := map[factory.Kind]factory.AdaptMode{}
	for _, p := range pairs {
		s, ok := scalar(p.val)
		word, good := stepWord(s, factory.AdaptWords)
		if !ok || !good || !stepNamed(p.name) {
			d.problems = append(d.problems, Problem{Line: p.line, Where: "adapt." + p.name, Why: "adapt names a pipeline and one of adapt, ask or fixed"})
			return
		}
		if word != string(factory.AdaptFree) {
			by[factory.Kind(p.name)] = factory.AdaptMode(word)
		}
	}
	if len(probs) == 0 {
		d.adaptBy, d.set.adapt = by, true
	}
}

// AboutMax is the longest one-line about a pipeline may carry, in bytes.
const AboutMax = 160

// readAbout reads `about:`, a map of pipeline name to one line. A line that
// is not one, or longer than [AboutMax], is a problem and the key is unread.
func (d *draft) readAbout(n *yaml.Node) {
	pairs, probs := mapping(n)
	d.problems = append(d.problems, tag("about", probs)...)
	if n.Kind != yaml.MappingNode {
		return
	}
	by := map[factory.Kind]string{}
	for _, p := range pairs {
		s, ok := scalar(p.val)
		s = strings.TrimSpace(s)
		if !ok || !stepNamed(p.name) || s == "" || len(s) > AboutMax || strings.ContainsAny(s, "\r\n") {
			d.problems = append(d.problems, Problem{Line: p.line, Where: "about." + p.name, Why: fmt.Sprintf("about names a pipeline and says what it is for in one line of at most %d bytes", AboutMax)})
			return
		}
		by[factory.Kind(p.name)] = s
	}
	if len(probs) == 0 {
		d.about, d.set.about = by, true
	}
}

func (d *draft) readMerge(n *yaml.Node) {
	pairs, probs := mapping(n)
	d.problems = append(d.problems, tag("merge", probs)...)
	if n.Kind != yaml.MappingNode {
		return
	}
	for _, p := range pairs {
		switch p.name {
		case "auto":
			s, ok := scalar(p.val)
			on, good := onOff(s)
			if !ok || !good {
				d.problems = append(d.problems, Problem{Line: p.line, Where: "merge.auto", Why: "auto-merge is on or off"})
				continue
			}
			d.merge.Auto = on
			d.set.mergeAuto = true
		case "method":
			s, ok := scalar(p.val)
			method, good := stepWord(s, factory.MergeMethods)
			if !ok || !good {
				d.problems = append(d.problems, Problem{Line: p.line, Where: "merge.method", Why: "method is merge, squash or rebase"})
				continue
			}
			d.merge.Method = method
			d.set.mergeMethod = true
		case "rules":
			rules, bad := mergeRulesOf(p.val)
			if bad != "" {
				d.problems = append(d.problems, Problem{Line: p.line, Where: "merge.rules", Why: bad})
				continue
			}
			d.merge.Rules = rules
			d.set.mergeRules = true
		default:
			d.problems = append(d.problems, Problem{Line: p.line, Where: "merge." + p.name, Why: "not a merge key"})
		}
	}
}

// onOff reads a yes-or-no word. YAML 1.1 spells on and off as booleans; the
// decoder keeps them as the words, so both spellings arrive here as text.
func onOff(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "on", "true", "yes":
		return true, true
	case "off", "false", "no":
		return false, true
	}
	return false, false
}

func (d *draft) readSize(n *yaml.Node) {
	pairs, probs := mapping(n)
	d.problems = append(d.problems, tag("size", probs)...)
	if n.Kind != yaml.MappingNode {
		return
	}
	for _, p := range pairs {
		switch p.name {
		case "pr_lines":
			bounds, ps, ok := lineBounds(p.val)
			d.problems = append(d.problems, tag("size.pr_lines", ps)...)
			if ok {
				d.prLines = bounds
				d.set.prLines = true
			}
		case "issue":
			s, ok := scalar(p.val)
			mode, good := normIssue(s)
			if !ok || !good {
				d.problems = append(d.problems, Problem{Line: p.line, Where: "size.issue", Why: "issue size is model or label"})
				continue
			}
			d.issue = mode
			d.set.issue = true
		default:
			d.problems = append(d.problems, Problem{Line: p.line, Where: "size." + p.name, Why: "not a size key"})
		}
	}
}

func (d *draft) readPipeline(n *yaml.Node) {
	pairs, probs := mapping(n)
	d.problems = append(d.problems, tag("pipeline", probs)...)
	if n.Kind != yaml.MappingNode {
		return
	}
	for _, p := range pairs {
		kind := factory.Kind(stepToken(p.name))
		if !validStepName(string(kind)) {
			d.problems = append(d.problems, Problem{Line: p.line, Where: "pipeline." + p.name, Why: "not a kind"})
			continue
		}
		if why := pipelineNameSuggestion(p.name, kind); why != "" {
			d.problems = append(d.problems, Problem{Line: p.line, Where: "pipeline." + p.name, Why: why, spelling: true})
		}
		names, ps, ok := nameList(p.val)
		d.problems = append(d.problems, tag("pipeline."+string(kind), ps)...)
		if !ok {
			continue
		}
		d.pipeline[kind] = names
		d.set.pipeline[kind] = true
	}
}

func (d *draft) readSteps(n *yaml.Node) {
	pairs, probs := mapping(n)
	d.problems = append(d.problems, tag("steps", probs)...)
	if n.Kind != yaml.MappingNode {
		return
	}
	for _, p := range pairs {
		name := stepToken(p.name)
		if !validStepName(name) {
			d.problems = append(d.problems, Problem{Line: p.line, Where: "steps." + p.name, Why: "a step name is lowercase letters, digits and hyphens, 2 to 32"})
			continue
		}
		if _, ok := d.steps[name]; ok {
			d.problems = append(d.problems, Problem{Line: p.line, Where: "steps." + name, Why: "named twice; the first is kept"})
			continue
		}
		step, ps := readStep(p.val)
		d.problems = append(d.problems, tag("steps."+name, ps)...)
		if step.broken {
			continue
		}
		d.steps[name] = step.step
	}
}

type stepRead struct {
	step   Step
	broken bool
}

func readStep(n *yaml.Node) (stepRead, []Problem) {
	if n.Kind == yaml.ScalarNode && n.Tag != "!!null" {
		prompt := strings.TrimSpace(n.Value)
		return stepRead{step: Step{Prompt: prompt, wrotePrompt: true}}, nil
	}
	if n.Tag == "!!null" || n.Kind == 0 {
		return stepRead{step: Step{wrotePrompt: true}}, nil
	}
	pairs, probs := mapping(n)
	if n.Kind != yaml.MappingNode {
		return stepRead{broken: true}, probs
	}
	var step Step
	badWhen := 0
	for _, p := range pairs {
		switch p.name {
		case "label":
			s, ok := scalar(p.val)
			if !ok {
				probs = append(probs, Problem{Line: p.line, Where: "label", Why: "a label is text"})
				continue
			}
			step.Label = strings.TrimSpace(s)
		case "prompt", "target":
			// `target:` is an agentfield step's prompt by its own name: the
			// reasoner, node.reasoner, that runs it.
			s, ok := scalar(p.val)
			if !ok {
				probs = append(probs, Problem{Line: p.line, Where: p.name, Why: "a " + p.name + " is a sentence"})
				continue
			}
			step.Prompt = strings.TrimSpace(s)
			step.wrotePrompt = true
		case "input":
			in, bad := inputMap(p.val)
			if bad != "" {
				probs = append(probs, Problem{Line: p.line, Where: "input", Why: bad})
				continue
			}
			step.Input = in
		case "until":
			s, ok := scalar(p.val)
			if !ok {
				probs = append(probs, Problem{Line: p.line, Where: "until", Why: "until is a sentence"})
				continue
			}
			step.Until = strings.TrimSpace(s)
			step.wroteUntil = true
		case "max":
			m, err := intOf(p.val)
			if err != nil || m < 1 {
				probs = append(probs, Problem{Line: p.line, Where: "max", Why: "max is a number of rounds, 1 or more"})
				continue
			}
			step.Max = m
			step.wroteMax = true
		case "kind":
			// AN UNREADABLE KIND IS NEVER A CHAT: a misspelt gate would let a
			// model run where a person was meant to sit. The step holds.
			s, ok := scalar(p.val)
			k, good := kindWord(s)
			if !ok || !good {
				why := "kind is chat, check, gate, post or agentfield; until it is one, the run holds at this step for a person"
				probs = append(probs, Problem{Line: p.line, Where: p.name, Why: why})
				step.hold = why
				continue
			}
			step.Kind = k
		case "when":
			n := len(probs)
			step.When = enumWord(p, factory.WhenWords, "when is one of "+strings.Join(factory.WhenWords, ", "), &probs)
			if len(probs) > n {
				badWhen = p.line
			}
		case "effort":
			step.Effort = enumWord(p, factory.EffortWords, "effort is cheap or strong; leave it out for the default", &probs)
		case "model":
			// A model id is the engine's to know; the file only spells one.
			s, ok := scalar(p.val)
			if s = strings.TrimSpace(s); !ok || s == "" || !factory.ModelID(s) {
				probs = append(probs, Problem{Line: p.line, Where: p.name, Why: "model is one model id with no spaces; leave it out for the job's model"})
				continue
			}
			step.Model = s
		case "fanout":
			step.Fanout = enumWord(p, StepFanouts, "fanout is one, per-file, per-finding or per-claim", &probs)
		case "who":
			// AN UNREADABLE APPROVER IS NEVER "ANYONE": the step is read as
			// waiting on the job's person, and the file says why.
			s, ok := scalar(p.val)
			w, good := factory.ApproverWord(s)
			if !ok || !good {
				probs = append(probs, Problem{Line: p.line, Where: p.name, Why: "who is @handle or operator; leave it out for the job's person"})
				continue
			}
			step.Who = w
		case "who_paths":
			// AN UNREADABLE PER-PATH APPROVER IS NEVER "ANYONE": none of the
			// list is kept, the step waits on its default, and the file says why.
			paths, bad := whoPathsOf(p.val)
			if bad != "" {
				probs = append(probs, Problem{Line: p.line, Where: p.name, Why: bad})
				continue
			}
			step.WhoPaths = paths
		case "pass":
			// AN UNREADABLE PASS WORD IS NEVER "THE MANAGER": the step is read
			// as a person's alone, and the file says why.
			s, ok := scalar(p.val)
			w, good := factory.PassWord(s)
			if !ok || !good {
				probs = append(probs, Problem{Line: p.line, Where: p.name, Why: "pass is person, manager, or manager when <a condition the manager judges>; until it is one, only a person passes this step"})
				step.Pass = factory.PassPerson
				continue
			}
			step.Pass = w
		default:
			probs = append(probs, Problem{Line: p.line, Where: p.name, Why: "a step is a prompt, a kind, when, effort, a model, fanout, an until, a max, for a person who and pass, and for an agentfield step its target and input"})
		}
	}
	// An unreadable condition costs a chat or a check money when it falls back
	// to always. A post acts on the forge, so it holds rather than act on
	// every item its author meant to spare.
	if badWhen > 0 && step.Kind == string(factory.StagePost) && step.hold == "" {
		why := "a post with a condition the runner cannot read holds here for a person"
		probs = append(probs, Problem{Line: badWhen, Where: "when", Why: why})
		step.hold = why
	}
	if step.Model != "" && step.Kind != "" {
		probs = append(probs, Problem{Where: "model", Why: "only a chat step runs on a model; this one is ignored"})
		step.Model = ""
	}
	if len(step.Input) > 0 && step.Kind != string(factory.StageAgentField) {
		probs = append(probs, Problem{Where: "input", Why: "only an agentfield step takes an input; this one is ignored"})
		step.Input = nil
	}
	return stepRead{step: step}, probs
}

// inputMap reads an agentfield step's input: a map of the reasoner's field
// names to text with the job's {placeholders}. It answers why it cannot.
func inputMap(n *yaml.Node) (map[string]string, string) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, "input is a map of the reasoner's field names to text, such as goal: \"{title}\""
	}
	out := map[string]string{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		key, ok := scalar(k)
		val, vok := scalar(v)
		if !ok || strings.TrimSpace(key) == "" || !vok {
			return nil, "input is a map of the reasoner's field names to text, such as goal: \"{title}\""
		}
		if bad := factory.AgentFieldInputProblem(val); bad != "" {
			return nil, "input." + key + ": " + bad
		}
		out[strings.TrimSpace(key)] = val
	}
	return out, ""
}

// WhoPathsMost is how many per-path approvers one step may name.
const WhoPathsMost = 32

// whoPathsOf reads who_paths: a list of {path, who}, each path a relative
// path rule and each who an approver word, no path twice.
func whoPathsOf(n *yaml.Node) ([]factory.PathApprover, string) {
	const shape = "who_paths is a list of {path, who}: a path such as auth/** and who as @handle, operator, or \"\" for the job's person"
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil, shape
	}
	if len(n.Content) > WhoPathsMost {
		return nil, fmt.Sprintf("who_paths names at most %d paths", WhoPathsMost)
	}
	var out []factory.PathApprover
	for _, item := range n.Content {
		if item.Kind != yaml.MappingNode {
			return nil, shape
		}
		var rule factory.PathApprover
		seenPath, seenWho := false, false
		for i := 0; i+1 < len(item.Content); i += 2 {
			key, _ := scalar(item.Content[i])
			val, ok := scalar(item.Content[i+1])
			switch key {
			case "path":
				rule.Path, seenPath = strings.TrimSpace(val), ok
			case "who":
				w, good := factory.ApproverWord(val)
				if item.Content[i+1].Tag == "!!null" {
					w, good = "", true
				}
				if !good {
					return nil, "who_paths: who is @handle, operator, or \"\" for the job's person"
				}
				rule.Who, seenWho = w, true
			default:
				return nil, shape
			}
		}
		if bad := WhoPathProblem(rule.Path); !seenPath || !seenWho || bad != "" {
			if bad == "" {
				bad = shape
			}
			return nil, bad
		}
		for _, have := range out {
			if have.Path == rule.Path {
				return nil, "who_paths names " + rule.Path + " twice"
			}
		}
		out = append(out, rule)
	}
	return out, ""
}

// WhoPathProblem is why path cannot be a per-path approver's path, or "": a
// relative path rule of at most 200 bytes, with no .. segment.
func WhoPathProblem(path string) string {
	switch p := strings.TrimSpace(path); {
	case p == "":
		return "who_paths: a path is required, such as auth/**"
	case len(p) > 200:
		return "who_paths: a path is at most 200 bytes"
	case strings.ContainsAny(p, "\x00\n\r"):
		return "who_paths: a path is one line"
	case slices.Contains(strings.Split(strings.ReplaceAll(p, "\\", "/"), "/"), ".."):
		return "who_paths: a path has no .. segment"
	}
	return ""
}

// enumWord reads one runtime word. A word outside the vocabulary is a problem
// and reads as the default, so a typo never becomes a stage setting.
func enumWord(p pair, words []string, why string, probs *[]Problem) string {
	if s, ok := scalar(p.val); ok {
		if w, good := stepWord(s, words); good {
			return w
		}
	}
	*probs = append(*probs, Problem{Line: p.line, Where: p.name, Why: why})
	return ""
}

func (d draft) file(defaults bool) File {
	var f File
	if defaults {
		f = Defaults()
	} else {
		f.Start.Labels = []string{}
		f.Start.Never = []string{}
		f.Start.AskFirst = []string{}
		f.Pipeline = map[factory.Kind][]string{}
		f.Steps = map[string]Step{}
		f.Fixed = []string{}
		f.Rules = []string{}
	}
	f.Problems = append([]Problem{}, d.problems...)
	f.set = d.set
	if d.set.defaultBudget {
		f.DefaultBudget = d.defaultBudget
	}
	if d.set.labels {
		f.Start.Labels = d.labels
	}
	if d.set.maxSize {
		f.Start.MaxSize = d.maxSize
	}
	if d.set.maxCost {
		f.Start.MaxCost = d.maxCost
	}
	if d.set.never {
		f.Start.Never = d.never
	}
	if d.set.askFirst {
		f.Start.AskFirst = d.askFirst
	}
	if d.set.prLines {
		f.Size.PRLines = d.prLines
	}
	if d.set.issue {
		f.Size.Issue = d.issue
	}
	if len(d.set.pipeline) > 0 {
		if f.Pipeline == nil {
			f.Pipeline = map[factory.Kind][]string{}
		}
		for kind, names := range d.pipeline {
			f.Pipeline[kind] = append([]string(nil), names...)
		}
	}
	for name, step := range d.steps {
		if defaults {
			base := f.Steps[name]
			base.Label = step.Label
			if step.wrotePrompt {
				base.Prompt = step.Prompt
				base.wrotePrompt = true
			}
			if step.wroteUntil {
				base.Until = step.Until
				base.wroteUntil = true
			} else if step.wrotePrompt && base.Until == factory.UntilNoNewFailures {
				// A repository's own Test prompt keeps the strict rule it inherited
				// before baseline comparison unless the file opts in explicitly.
				base.Until = factory.UntilGreen
			}
			if step.wroteMax {
				base.Max = step.Max
				base.wroteMax = true
			}
			base.Kind, base.When, base.Effort, base.Fanout, base.Who, base.Pass, base.hold, base.Input = step.Kind, step.When, step.Effort, step.Fanout, step.Who, step.Pass, step.hold, step.Input
			base.WhoPaths = step.WhoPaths
			base.Model = step.Model
			if base.Kind != "" {
				// A shipped prompt and stop sentence are words for a model. A
				// check would run the prompt in a shell and a post would read it
				// as a verb, so a step of another kind keeps only its own words.
				if !step.wrotePrompt {
					base.Prompt = ""
				}
				if !step.wroteUntil {
					base.Until = ""
				}
				f.Steps[name] = base
				continue
			}
			if step.wrotePrompt && strings.TrimSpace(step.Prompt) == "" && !factory.ApproveWord(name) {
				f.Problems = append(f.Problems, Problem{Where: "steps." + name, Why: "a step needs a prompt"})
				if b, ok := builtinTable[name]; ok {
					base.Prompt = b.Prompt
					base.wrotePrompt = false
				}
			}
			f.Steps[name] = base
			continue
		}
		f.Steps[name] = step
	}
	if d.set.fixed {
		f.Fixed = append([]string(nil), d.fixed...)
	}
	if d.set.rules {
		f.Rules = append([]string(nil), d.rules...)
	}
	if d.set.adapt {
		f.Adapt, f.AdaptKinds = d.adapt, d.adaptBy
	}
	if d.set.mergeAuto {
		f.Merge.Auto = d.merge.Auto
	}
	if d.set.mergeMethod {
		f.Merge.Method = d.merge.Method
	}
	if d.set.mergeRules {
		f.Merge.Rules = d.merge.Rules
	}
	if d.set.about {
		f.About = d.about
		for kind := range f.About {
			if _, named := f.Pipeline[kind]; !named {
				f.Problems = append(f.Problems, Problem{Where: "about." + string(kind), Why: string(kind) + " is not a pipeline in this file"})
			}
		}
	}
	if defaults {
		f.resolve()
	}
	f.clean(defaults)
	return f
}

// resolve fills a built-in prompt and until wherever the file left them out.
// AN EMPTY PROMPT DOES NOT DELETE A BUILT-IN: the shipped sentence stays, and
// the empty write is a problem from the reader.
func (f *File) resolve() {
	if f.Steps == nil {
		f.Steps = map[string]Step{}
	}
	for name, builtin := range builtinTable {
		got, ok := f.Steps[name]
		if !ok {
			f.Steps[name] = builtin
			continue
		}
		if got.Kind != "" {
			continue // a shipped prompt is a model's; see draft.file
		}
		if strings.TrimSpace(got.Prompt) == "" {
			got.Prompt = builtin.Prompt
		}
		if strings.TrimSpace(got.Until) == "" && !got.wroteUntil {
			got.Until = builtin.Until
		}
		f.Steps[name] = got
	}
}

func (f *File) clean(requireStep bool) {
	for name, step := range f.Steps {
		if unsupportedBaselinePolicy(name, step.Kind, step.Until) {
			f.Problems = append(f.Problems, Problem{Where: "steps." + name + ".until", Why: baselinePolicyScope})
			if step.hold == "" {
				step.hold = baselinePolicyScope
			}
			f.Steps[name] = step
		}
		if factory.ApproveWord(name) && step.wrotePrompt && strings.TrimSpace(step.Prompt) != "" {
			f.Problems = append(f.Problems, Problem{Where: "steps." + name, Why: "approve is a person and has no prompt"})
			step.Prompt = ""
			step.wrotePrompt = false
			f.Steps[name] = step
		}
		// A person step is only ever a gate: it is not written to the file, so a
		// runtime word kept on it would be dropped without a word.
		// Only a person waits on someone: who on any other step is dropped.
		if step.Who != "" && !factory.ApproveWord(name) && step.Kind != string(factory.StageGate) {
			f.Problems = append(f.Problems, Problem{Where: "steps." + name + ".who", Why: "only approve or a gate waits on someone"})
			step.Who = ""
			f.Steps[name] = step
		}
		if len(step.WhoPaths) > 0 && !factory.ApproveWord(name) && step.Kind != string(factory.StageGate) {
			f.Problems = append(f.Problems, Problem{Where: "steps." + name + ".who_paths", Why: "only approve or a gate waits on someone"})
			step.WhoPaths = nil
			f.Steps[name] = step
		}
		if step.Pass != "" && !factory.ApproveWord(name) && step.Kind != string(factory.StageGate) {
			f.Problems = append(f.Problems, Problem{Where: "steps." + name + ".pass", Why: "only approve or a gate is passed by someone"})
			step.Pass = ""
			f.Steps[name] = step
		}
		if factory.ApproveWord(name) {
			step := f.Steps[name]
			if step.When != "" || step.Effort != "" || step.Fanout != "" || (step.Kind != "" && step.Kind != string(factory.StageGate)) {
				f.Problems = append(f.Problems, Problem{Where: "steps." + name, Why: "approve is a person; it has no kind, condition, effort or fanout"})
				step.Kind, step.When, step.Effort, step.Fanout = "", "", "", ""
				f.Steps[name] = step
			}
			continue
		}
		// A hold found where the step was read is named there already. A
		// personal step (requireStep false) only tightens the repository's, so
		// a prompt it leaves out is no opinion, not a missing command.
		if step.hold == "" && requireStep {
			if why := step.holdWhy(); why != "" {
				f.Problems = append(f.Problems, Problem{Where: "steps." + name, Why: why})
			}
		}
		if _, free := mechanicalUntil(step.Until); free && step.Kind == string(factory.StageGate) {
			f.Problems = append(f.Problems, Problem{Where: "steps." + name + ".until", Why: "a gate is a person and stops when they answer; until is not read"})
		}
	}
	for kind, names := range f.Pipeline {
		f.Pipeline[kind] = f.cleanNames(kind, names, requireStep)
	}
	if f.set.fixed {
		var fixed []string
		seen := map[string]bool{}
		for _, name := range f.Fixed {
			if seen[name] {
				continue
			}
			if !validStepName(name) {
				f.Problems = append(f.Problems, Problem{Where: "fixed", Why: name + " is not a step name"})
				continue
			}
			seen[name] = true
			fixed = append(fixed, name)
		}
		if fixed == nil {
			fixed = []string{}
		}
		f.Fixed = fixed
	}
}

func (f *File) cleanNames(kind factory.Kind, names []string, requireStep bool) []string {
	var out []string
	seen := map[string]bool{}
	where := "pipeline." + string(kind)
	for _, name := range names {
		if seen[name] {
			f.Problems = append(f.Problems, Problem{Where: where, Why: name + " is named twice"})
			continue
		}
		if !validStepName(name) {
			f.Problems = append(f.Problems, Problem{Where: where, Why: name + " is not a step name"})
			continue
		}
		if requireStep && !factory.ApproveWord(name) {
			step, ok := f.Steps[name]
			// A person needs no prompt, and a step that holds must stay where it
			// is: dropping either would let the steps after it run unwatched.
			if !ok || strings.TrimSpace(step.Prompt) == "" && !step.isGate() {
				f.Problems = append(f.Problems, Problem{Where: where, Why: name + " is not a step; write it under steps"})
				continue
			}
			if _, err := factory.StageWord(strings.ReplaceAll(name, "-", "")); err != nil && step.isGate() {
				f.Problems = append(f.Problems, Problem{Where: where, Why: name + " is not a name the runner can run; it holds there as an approve step"})
			}
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) > factory.StageMost {
		f.Problems = append(f.Problems, Problem{Where: where, Why: factory.ErrNineStages.Error()})
		out = out[:factory.StageMost]
	}
	if out == nil {
		out = []string{}
	}
	return out
}

type pair struct {
	name string
	line int
	val  *yaml.Node
}

func mapping(n *yaml.Node) ([]pair, []Problem) {
	if n == nil || n.Tag == "!!null" {
		return nil, nil
	}
	if n.Kind != yaml.MappingNode {
		return nil, []Problem{{Line: n.Line, Why: "expected a map"}}
	}
	var out []pair
	seen := map[string]int{}
	var probs []Problem
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, val := n.Content[i], n.Content[i+1]
		if key.Kind != yaml.ScalarNode {
			probs = append(probs, Problem{Line: key.Line, Why: "a key is a word"})
			continue
		}
		name := strings.TrimSpace(key.Value)
		if prev, ok := seen[name]; ok {
			probs = append(probs, Problem{Line: key.Line, Where: name, Why: "named twice; line " + strconv.Itoa(prev) + " is kept"})
			continue
		}
		seen[name] = key.Line
		if val.Kind == yaml.AliasNode {
			probs = append(probs, Problem{Line: val.Line, Where: name, Why: "an alias is not read"})
			continue
		}
		out = append(out, pair{name: name, line: key.Line, val: val})
	}
	return out, probs
}

func stringList(n *yaml.Node) ([]string, []Problem, bool) {
	if n == nil || n.Tag == "!!null" {
		return []string{}, nil, true
	}
	if n.Kind != yaml.SequenceNode {
		return nil, []Problem{{Line: n.Line, Why: "expected a list"}}, false
	}
	var out []string
	var probs []Problem
	for _, c := range n.Content {
		if c.Kind != yaml.ScalarNode || c.Tag == "!!null" {
			probs = append(probs, Problem{Line: c.Line, Why: "expected a sentence"})
			continue
		}
		s := strings.TrimSpace(c.Value)
		if s == "" {
			continue
		}
		out = append(out, s)
	}
	if out == nil {
		out = []string{}
	}
	return out, probs, true
}

func nameList(n *yaml.Node) ([]string, []Problem, bool) {
	names, probs, ok := stringList(n)
	if !ok {
		return nil, probs, false
	}
	for i, name := range names {
		names[i] = stepToken(name)
	}
	return names, probs, true
}

func lineBounds(n *yaml.Node) ([2]int, []Problem, bool) {
	why := Problem{Line: n.Line, Why: "pr_lines is two numbers, the S bound then the M bound"}
	if n == nil || n.Kind != yaml.SequenceNode || len(n.Content) != 2 {
		return [2]int{}, []Problem{why}, false
	}
	lo, errLo := intOf(n.Content[0])
	hi, errHi := intOf(n.Content[1])
	if errLo != nil || errHi != nil || lo < 0 || hi < 0 || lo > hi {
		return [2]int{}, []Problem{why}, false
	}
	return [2]int{lo, hi}, nil, true
}

func scalar(n *yaml.Node) (string, bool) {
	if n == nil || n.Kind != yaml.ScalarNode || n.Tag == "!!null" {
		return "", false
	}
	return n.Value, true
}

func intOf(n *yaml.Node) (int, error) {
	v, err := floatOf(n)
	if err != nil || v != math.Trunc(v) || v < 0 || v > 1e9 {
		return 0, errors.New("not a whole number")
	}
	return int(v), nil
}

func floatOf(n *yaml.Node) (float64, error) {
	if n == nil || n.Kind != yaml.ScalarNode {
		return 0, errors.New("not a number")
	}
	switch n.Tag {
	case "!!int", "!!float", "!!str":
		return strconv.ParseFloat(strings.TrimSpace(n.Value), 64)
	default:
		return 0, errors.New("not a number")
	}
}

func tag(where string, ps []Problem) []Problem {
	if ps == nil {
		return nil
	}
	out := make([]Problem, len(ps))
	for i, p := range ps {
		if p.Where == "" {
			p.Where = where
		} else if !strings.Contains(p.Where, ".") && where != "" {
			p.Where = where + "." + p.Where
		}
		out[i] = p
	}
	return out
}

func normSize(s string) (string, bool) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "XS", "S", "M", "L", "XL":
		return strings.ToUpper(strings.TrimSpace(s)), true
	default:
		return "", false
	}
}

func normIssue(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case DefaultIssueMode, IssueModeLabel:
		return strings.ToLower(strings.TrimSpace(s)), true
	default:
		return "", false
	}
}

func stepToken(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func validStepName(name string) bool {
	if len(name) < 2 || len(name) > 32 {
		return false
	}
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '-' && i > 0 && i < len(name)-1:
		default:
			return false
		}
	}
	return true
}

func dedupe(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	if out == nil {
		return []string{}
	}
	return out
}

func dedupeFold(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		key := strings.ToLower(strings.TrimSpace(s))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, strings.TrimSpace(s))
	}
	if out == nil {
		return []string{}
	}
	return out
}
