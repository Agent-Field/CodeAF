package appwire

// FeatureKnowledgeExclusions names an engine that serves knowledge.exclude
// and whose snapshot carries excluded_chats.
const FeatureKnowledgeExclusions = "knowledge.exclusions"

// KnowledgeExclusion is the chats learning will not read.
type KnowledgeExclusion struct {
	Excluded []string `json:"excluded"`
}

// KnowledgeExcluder keeps the person's own exclusions from learning.
type KnowledgeExcluder interface {
	KnowledgeExclude(chat string, exclude bool) (KnowledgeExclusion, error)
}

func init() {
	// knowledge.exclude {chat, exclude} tells learning never to read a chat
	// (exclude true) or to read it again (false), from the next pass on.
	// What was already learned from it stays until the person removes it.
	// Only the person marks a chat: nothing is excluded by guessing what is
	// sensitive.
	methods["knowledge.exclude"] = typed(func(e Engine, p struct {
		Chat    string `json:"chat"`
		Exclude bool   `json:"exclude"`
	}) (*KnowledgeExclusion, error) {
		if p.Chat == "" || len(p.Chat) > 256 {
			return nil, Errorf(CodeBadParams, "knowledge.exclude needs a chat")
		}
		x, ok := e.(KnowledgeExcluder)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot exclude a chat from learning")
		}
		out, err := x.KnowledgeExclude(p.Chat, p.Exclude)
		if err != nil {
			return nil, err
		}
		out.Excluded = nonNil(out.Excluded)
		return &out, nil
	})
}
