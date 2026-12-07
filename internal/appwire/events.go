package appwire

import (
	"reflect"

	"github.com/Agent-Field/codeaf/internal/session"
)

// eventShapes is the type each event's data is. An event emitted with any
// other type is a contract break; the test recorders check every event they
// see against this table, and the schema is generated from it.
var eventShapes = map[string]reflect.Type{
	EventAgentsToolCall:    reflect.TypeFor[AgentsToolCall](),
	EventPairChanged:       reflect.TypeFor[PairResult](),
	EventChatChanged:       reflect.TypeFor[ChatChanged](),
	EventChatRemoved:       reflect.TypeFor[ChatRemoved](),
	EventSyncChanged:       reflect.TypeFor[SyncChanged](),
	EventHello:             reflect.TypeFor[Hello](),
	EventAgentChanged:      reflect.TypeFor[AgentChanged](),
	EventTurnStarted:       reflect.TypeFor[TurnStarted](),
	EventTurnDelta:         reflect.TypeFor[TurnDelta](),
	EventTurnTool:          reflect.TypeFor[TurnTool](),
	EventModelAvailability: reflect.TypeFor[session.ModelAvailability](),
	EventTurnDone:          reflect.TypeFor[TurnDone](),
	EventTurnThinking:      reflect.TypeFor[TurnThinking](),
	EventTurnThinkingDone:  reflect.TypeFor[TurnThinkingDone](),
	EventTurnRetrying:      reflect.TypeFor[TurnRetrying](),
	EventTurnLong:          reflect.TypeFor[TurnLong](),
	EventCrewProposalDelta: reflect.TypeFor[CrewProposalDelta](),
	EventAskOpened:         reflect.TypeFor[AskOpened](),
	EventAskClosed:         reflect.TypeFor[AskClosed](),
	EventEntryAdded:        reflect.TypeFor[EntryAdded](),
	EventSpendChanged:      reflect.TypeFor[SpendChanged](),
	EventTaskChanged:       reflect.TypeFor[TaskChanged](),
	EventQueueChanged:      reflect.TypeFor[QueueChanged](),
	EventNoteChanged:       reflect.TypeFor[NoteChanged](),
	EventQuickChanged:      reflect.TypeFor[QuickChangedEvent](),
	EventProcessChanged:    reflect.TypeFor[ProcessChanged](),
	EventProcessOutput:     reflect.TypeFor[ProcessOutput](),
	EventToolOutput:        reflect.TypeFor[ToolOutputEvent](),
	EventCrewChanged:       reflect.TypeFor[CrewChanged](),
	EventCrewRemoved:       reflect.TypeFor[CrewRemoved](),
	EventCrewLog:           reflect.TypeFor[CrewLogEvent](),
	EventCrewItem:          reflect.TypeFor[CrewItemEvent](),
	EventMemberChanged:     reflect.TypeFor[MemberChanged](),
	EventDecisionOpened:    reflect.TypeFor[DecisionEvent](),
	EventDecisionChanged:   reflect.TypeFor[DecisionEvent](),
	EventInboxAdded:        reflect.TypeFor[InboxAddedEvent](),
	EventInboxResolved:     reflect.TypeFor[InboxResolvedEvent](),
	EventInboxCounts:       reflect.TypeFor[InboxCounts](),
	EventOrderChanged:      reflect.TypeFor[OrderChanged](),
	EventOrderRemoved:      reflect.TypeFor[OrderRemoved](),
	EventOrderFired:        reflect.TypeFor[OrderFired](),
	EventOrderMissed:       reflect.TypeFor[OrderChanged](),
	EventOrderAsking:       reflect.TypeFor[OrderFired](),
	EventKnowledgeChanged:  reflect.TypeFor[KnowledgeRevision](),
	EventSettingsChanged:   reflect.TypeFor[SettingsChanged](),
	EventProviderChanged:   reflect.TypeFor[ProviderChanged](),
	EventModelsChanged:     reflect.TypeFor[Empty](),
	EventDevicesChanged:    reflect.TypeFor[DevicesResult](),
	EventLog:               reflect.TypeFor[Log](),

	EventCollectionChanged: reflect.TypeFor[CollectionChanged](),
}
