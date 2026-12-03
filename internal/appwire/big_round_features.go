package appwire

// The engine big round's local feature words (Library, Settings, Work, Chats,
// Project). Each word names a field or method an older engine does not send,
// so a desk binds it only when the word is in hello.

// FeatureTaskBaseBranch names an engine whose task reads carry base_branch and
// base_commit: what the task's branch was cut from.
const FeatureTaskBaseBranch = "tasks.base_branch"

// FeatureFileChangeKind names an engine whose file rows can carry change.
const FeatureFileChangeKind = "tasks.file_change_kind"

// FeaturePeopleJoinedAt names an engine whose factory.people rows carry
// joined_at.
const FeaturePeopleJoinedAt = "factory.people_joined_at"

// FeatureOrgSkillDescription names an engine whose org skill catalog rows
// carry description.
const FeatureOrgSkillDescription = "skills.org_catalog_description"

// FeatureAgentWorkstreamRow names an engine whose agent rows carry the
// conversation's workstream mark.
const FeatureAgentWorkstreamRow = "agents.workstream_row"

// FeatureOrgSkillTotal names an engine whose org skill catalog carries total.
const FeatureOrgSkillTotal = "skills.org_catalog_total"

// FeatureDevicesOSVersion names an engine whose own devices row carries
// os_version.
const FeatureDevicesOSVersion = "devices.os_version"

// FeaturePeopleEmail names an engine whose factory.people rows carry email
// for the operator.
const FeaturePeopleEmail = "org.people_email"

// FeatureCrewsMessages names an engine whose local crews carry messages.
const FeatureCrewsMessages = "crews.messages"

// FeatureSpendLedgerWorkstream names an engine whose spend.ledger rows carry
// the conversation's project mark as workstream.
const FeatureSpendLedgerWorkstream = "spend.ledger_workstream"

// FeatureSpendReportWorkstream names an engine whose spend.report cells carry
// workstream, so a Project breakdown groups cells by it.
const FeatureSpendReportWorkstream = "spend.report_workstream"

// FeatureRolesSkills names an engine whose roles keep skills, turned on in a
// chat roles.start makes.
const FeatureRolesSkills = "roles.skills"

// FeatureRolesDayBudget names an engine whose roles keep day_budget_usd and
// hold every chat of the role to it together.
const FeatureRolesDayBudget = "roles.day_budget"

// FeaturePluginsScopeUsedBy names an engine whose plugins.list rows carry
// scope and used_by.
const FeaturePluginsScopeUsedBy = "plugins.scope_used_by"

// FeatureSettingsFollowFocus names an engine whose settings keep follow_focus.
const FeatureSettingsFollowFocus = "settings.follow_focus"

// FeatureSkillsPersonalFileSizes names an engine whose skills.personal_read
// answers file_sizes beside files.
const FeatureSkillsPersonalFileSizes = "skills.personal_file_sizes"

// FeatureSkillsUses names an engine whose skills.personal_read answers uses.
const FeatureSkillsUses = "skills.uses"

// FeatureSearchMessageWorkstream names an engine whose personal message hits
// in search.all carry the chat's project mark as workstream.
const FeatureSearchMessageWorkstream = "search.message_workstream"

// FeatureEntryMessageSeq says local transcript entries carry
// [Entry.MessageSeq], the search row their message was posted as.
const FeatureEntryMessageSeq = "agents.entry_message_seq"

// FeatureSearchMessageEntry says search.all message hits carry [Hit.Entry].
const FeatureSearchMessageEntry = "search.message_entry"

// FeatureEntriesAround says agents.entries takes around.
const FeatureEntriesAround = "agents.entries_around"

// ChatEntryAroundReader reads the page around one entry of a chat.
type ChatEntryAroundReader interface {
	EntriesAround(id, around string, limit int) (EntriesResult, error)
}

// EntryMessageSeqSayer is an engine whose entries carry [Entry.MessageSeq].
type EntryMessageSeqSayer interface{ SaysEntryMessageSeq() bool }

func withBigRoundFeatures(hello Hello, e Engine) Hello {
	hello = withDevicesChatShareFeature(hello, e)
	if _, ok := e.(ChatEntryAroundReader); ok {
		hello = withFeature(hello, FeatureEntriesAround)
	}
	if m, ok := e.(EntryMessageSeqSayer); ok && m.SaysEntryMessageSeq() {
		hello = withFeature(hello, FeatureEntryMessageSeq)
		hello = withFeature(hello, FeatureSearchMessageEntry)
	}
	if _, ok := e.(Worker); ok {
		hello = withFeature(hello, FeatureTaskBaseBranch)
		hello = withFeature(hello, FeatureFileChangeKind)
	}
	if _, ok := e.(RoleFromChatter); ok {
		hello = withFeature(hello, FeatureRolesFromChat)
		hello = withFeature(hello, FeatureRolesSkills)
		hello = withFeature(hello, FeatureRolesDayBudget)
	}
	if _, ok := e.(RoleSpender); ok {
		hello = withFeature(hello, FeatureRolesSpend)
	}
	if _, ok := e.(Plugins); ok {
		hello = withFeature(hello, FeaturePluginsListCapabilities)
		hello = withFeature(hello, FeaturePluginsScopeUsedBy)
	}
	if _, ok := e.(PluginsGoogleDay); ok {
		hello = withFeature(hello, FeaturePluginsGoogleDay)
	}
	if _, ok := e.(SpendLedgerer); ok {
		hello = withFeature(hello, FeatureSpendLedgerWorkstream)
	}
	if _, ok := e.(SpendReporter); ok {
		hello = withFeature(hello, FeatureSpendReportWorkstream)
	}
	if _, ok := e.(Worker); ok {
		hello = withFeature(hello, FeatureSearchMessageWorkstream)
	}
	if _, ok := e.(PersonalSkillReader); ok {
		hello = withFeature(hello, FeatureSkillsPersonalFileSizes)
		hello = withFeature(hello, FeatureSkillsUses)
	}
	if _, ok := e.(Worker); ok {
		hello = withFeature(hello, FeatureSettingsFollowFocus)
	}
	if _, ok := e.(InviteInbox); ok {
		hello = withFeature(hello, FeatureInvitesInbox)
	}
	if _, ok := e.(Crewer); ok {
		hello = withFeature(hello, FeatureCrewsMessages)
	}
	if _, ok := e.(CrewSeater); ok {
		hello = withFeature(hello, FeatureCrewsProposeSeat)
	}
	if _, ok := e.(DeviceManager); ok {
		hello = withFeature(hello, FeatureDevicesOSVersion)
	}
	if _, ok := e.(PersonalSkillReader); ok {
		hello = withFeature(hello, FeatureSkillsPersonalRead)
	}
	if _, ok := e.(AgentWorkstreamer); ok {
		hello = withFeature(hello, FeatureAgentWorkstreamRow)
	}
	if _, ok := e.(Factory); ok {
		hello = withFeature(hello, FeaturePeopleJoinedAt)
		hello = withFeature(hello, FeaturePeopleEmail)
		hello = withFeature(hello, FeatureOrgSkillDescription)
		hello = withFeature(hello, FeatureOrgSkillTotal)
	}
	return hello
}
