package appwire

// FeatureOrgAgentUses says factory.org_agents rows carry uses, the chats
// anyone started with the agent, and used_at, when the caller last did.
const FeatureOrgAgentUses = "org_agent_uses"

func init() { work2Features = append(work2Features, FeatureOrgAgentUses) }
