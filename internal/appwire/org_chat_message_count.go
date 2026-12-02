package appwire

// FeatureOrgChatMessageCount says factory.org_workstream_chats rows carry
// message_count: the person's messages and the agent's answers.
const FeatureOrgChatMessageCount = "org_chat_message_count"

func init() { work2Features = append(work2Features, FeatureOrgChatMessageCount) }
