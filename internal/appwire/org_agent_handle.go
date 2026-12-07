package appwire

// FeatureOrgAgentHandle says an organization's agents carry handle wherever
// they are listed (factory.org_agents, org.agents.reachable, a workstream's
// agents, a chat's agent): lowercase, unique among the organization's agents
// and set once. Members already carry theirs as handle.
const FeatureOrgAgentHandle = "org_agent.handle"

func init() { work2Features = append(work2Features, FeatureOrgAgentHandle) }
