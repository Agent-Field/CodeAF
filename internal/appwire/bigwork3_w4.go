package appwire

// FeatureOrgChatRunOn says factory.org_workstream_chat_new takes run_on
// ("server" or "runner:<id>", one of the caller's own computers) and chat
// rows carry it.
const FeatureOrgChatRunOn = "org_chat_run_on"

// Hello words of big-work3 lane w4. Add a line to the hook below for each
// new word, keyed on the interface the engine must implement.
func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgChatRunOn)
		}
		return hello
	})
}

// FeatureOrgChatParts says factory.org_workstream_chats rows carry parts:
// [{part, model}], the model each part of the chat uses.
const FeatureOrgChatParts = "org_chat_parts"

func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgChatParts)
		}
		return hello
	})
}

// FeatureOrgChatRunOnCaps says factory.org_workstream_agent answers
// local_cannot for a chat run on the caller's own computer: what still stops
// a turn there.
const FeatureOrgChatRunOnCaps = "org_chat_run_on_caps"

func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgChatRunOnCaps)
		}
		return hello
	})
}

// FeatureOrgChatLocalTurns says this engine runs a run_on chat's turns end to
// end: factory.org_chat_local_send quotes and runs them inside the fence, and
// what each turn spends is posted to the workstream with the chat's id. The
// desk offers "This computer" only while it is said.
const FeatureOrgChatLocalTurns = "org_chat_local_turns"

func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		_, org := e.(FactoryOrg)
		if _, runs := e.(OrgChatLocalRunner); org && runs {
			hello = withFeature(hello, FeatureOrgChatLocalTurns)
		}
		return hello
	})
}
