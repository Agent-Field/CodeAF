package main

import (
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/session"
)

// freshEngineFactoryStore keeps an in-process engine's factory store, opened
// once per process, from outliving the temporary home of the test that opened it.
//
// IT ALSO GIVES BACK THE FACTORY'S PARENT CONVERSATION CONFIG. The engine's open
// publishes its launch there for the whole process ([factoryProcess], read by
// [factoryWorkerParent]), and a test that opened one with a one-model pin left
// that pin for whichever test ran next in the same process: triage then answered
// the pinned model where a profile that cannot meet its one model must refuse
// (TestFactoryParentRefusesAnOneModelItCannotMeet failed whenever test sharding
// put it after TestAppFactoryModelPoolRequiresOptIn).
func freshEngineFactoryStore(t *testing.T) {
	t.Helper()
	var parent session.Config
	setFactoryProcess(func() { parent = factoryProcess.parent })
	t.Cleanup(func() { setFactoryProcess(func() { factoryProcess.parent = parent }) })
	reset := func() {
		if factoryPollStop != nil {
			factoryPollStop()
			factoryPollStop = nil
		}
		if factoryTriageStop != nil {
			factoryTriageStop()
			factoryTriageStop = nil
		}
		factoryPoll = sync.Once{}
		factoryTriage = sync.Once{}
		factoryBusyClear = sync.Once{}
		// Store.Open holds no handles; dropping the memo releases the store.
		engineFactoryStore.once = sync.Once{}
		engineFactoryStore.store = nil
	}
	reset()
	t.Cleanup(reset)
}
