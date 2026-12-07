package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// Rebuild discards and reconstructs both materialized views solely by replaying
// the immutable event journal. The replacement happens in one transaction, so
// readers never observe a half-rebuilt graph.
func (s *Store) Rebuild() error {
	tx, err := s.beginWrite()
	if err != nil {
		return fmt.Errorf("rebuild: %w", err)
	}
	defer tx.Rollback()

	events, err := readEvents(tx)
	if err != nil {
		return fmt.Errorf("rebuild: %w", err)
	}
	if len(events) == 0 {
		return fmt.Errorf("rebuild: event journal has no spine event")
	}
	if _, err := tx.Exec(`DELETE FROM graph_fts`); err != nil {
		return fmt.Errorf("rebuild graph index: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM edges`); err != nil {
		return fmt.Errorf("rebuild edges: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM nodes`); err != nil {
		return fmt.Errorf("rebuild nodes: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM messages_fts`); err != nil {
		return fmt.Errorf("rebuild conversation index: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM conversation_fts`); err != nil {
		return fmt.Errorf("rebuild readable conversation index: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM messages`); err != nil {
		return fmt.Errorf("rebuild messages: %w", err)
	}
	// Sessions are derived from the messages that name them, so they are
	// discarded with the messages and minted again by the replay.
	if _, err := tx.Exec(`DELETE FROM sessions`); err != nil {
		return fmt.Errorf("rebuild sessions: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM agent_questions`); err != nil {
		return fmt.Errorf("rebuild agent questions: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM commands`); err != nil {
		return fmt.Errorf("rebuild commands: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM usage`); err != nil {
		return fmt.Errorf("rebuild usage: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM usage_turns`); err != nil {
		return fmt.Errorf("rebuild turn usage: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM transcript`); err != nil {
		return fmt.Errorf("rebuild transcript: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM task_budgets`); err != nil {
		return fmt.Errorf("rebuild task budgets: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM role_bindings`); err != nil {
		return fmt.Errorf("rebuild role bindings: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM surprises`); err != nil {
		return fmt.Errorf("rebuild surprises: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM self_inquiry_lines`); err != nil {
		return fmt.Errorf("rebuild self inquiry lines: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM self_receipts`); err != nil {
		return fmt.Errorf("rebuild self receipts: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM services_fts`); err != nil {
		return fmt.Errorf("rebuild service index: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM services`); err != nil {
		return fmt.Errorf("rebuild services: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM scope_aliases`); err != nil {
		return fmt.Errorf("rebuild scope aliases: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM question_practices`); err != nil {
		return fmt.Errorf("rebuild question practices: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM facts`); err != nil {
		return fmt.Errorf("rebuild facts: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM facts_fts`); err != nil {
		return fmt.Errorf("rebuild facts index: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM memory_durable_candidates; DELETE FROM memory_durable_topics; DELETE FROM memory_semantics; DELETE FROM memory_events; DELETE FROM memory_activation; DELETE FROM memory_topics; DELETE FROM memory_fingerprints; DELETE FROM memory_owner_counts; DELETE FROM memory_associations; DELETE FROM memory_maintenance`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM memories`); err != nil {
		return fmt.Errorf("rebuild memories: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM retrospective_watermark`); err != nil {
		return fmt.Errorf("rebuild retrospective watermark: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM resident_watermarks`); err != nil {
		return fmt.Errorf("rebuild resident watermarks: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM meta_parameters`); err != nil {
		return fmt.Errorf("rebuild meta parameters: %w", err)
	}
	for _, event := range events {
		if err := replayEvent(tx, event); err != nil {
			return fmt.Errorf("replay event %d (%s): %w", event.Seq, event.Kind, err)
		}
	}

	var roots, spine int
	if err := tx.QueryRow(`SELECT COUNT(*), COUNT(*) FILTER (WHERE id = ?) FROM nodes WHERE parent_id IS NULL`, RootID).Scan(&roots, &spine); err != nil {
		return fmt.Errorf("validate rebuilt spine: %w", err)
	}
	if roots != 1 || spine != 1 {
		return fmt.Errorf("validate rebuilt spine: got %d roots (%d permanent)", roots, spine)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("rebuild: %w", err)
	}
	return nil
}

func readEvents(tx *sql.Tx) ([]Event, error) {
	rows, err := tx.Query(`SELECT seq, ts, node_id, kind, payload FROM events ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]Event, 0)
	for rows.Next() {
		var event Event
		var timestamp, payload string
		if err := rows.Scan(&event.Seq, &timestamp, &event.NodeID, &event.Kind, &payload); err != nil {
			return nil, err
		}
		parsed, err := parseTime(timestamp)
		if err != nil {
			return nil, fmt.Errorf("parse event %d time: %w", event.Seq, err)
		}
		event.Time = parsed
		event.Payload = json.RawMessage(payload)
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return events, nil
}

func replayEvent(tx *sql.Tx, event Event) error {
	if ledgered[event.Kind] {
		skip, err := prepareSharedMemoryReplay(tx, event)
		if err != nil || skip {
			return err
		}
	}

	switch event.Kind {
	case EventSpineCreated:
		var payload spinePayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		_, err := tx.Exec(`
			INSERT INTO nodes (
			    id, parent_id, brief, stage, status, origin, session_id,
			    intent, created_seq, created_order, updated_seq, started_at
			) VALUES (?, NULL, ?, 0, ?, ?, ?, ?, ?, 0, ?, ?)`,
			payload.ID, payload.Brief, Running, payload.Provenance.Origin,
			nullIfEmpty(payload.Provenance.SessionID), payload.Provenance.Intent,
			event.Seq, event.Seq, formatTime(event.Time))
		if err != nil {
			return err
		}
		return refreshGraphFTS(tx, payload.ID)

	case EventSpineRepaired:
		return applySpineRepair(tx, event.Seq, event.Time)

	case EventServicePromoted:
		var payload servicePromotedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyServicePromoted(tx, payload, event.Seq)
	case EventServiceAdopted:
		var payload serviceAdoptedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyServiceAdoptedPayload(tx, event.NodeID, payload, event.Seq)
	case EventServiceStopped:
		return applyServiceStatus(tx, event.NodeID, ServiceStopped, event.Seq, 0)
	case EventServiceFailed:
		var payload serviceFailedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyServiceStatus(tx, event.NodeID, ServiceFailed, event.Seq, payload.RestartCount)
	case EventServiceRestarted:
		var payload serviceRestartedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyServiceRestarted(tx, event.NodeID, payload, event.Seq)
	case EventServiceRested:
		var payload serviceFailedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyServiceStatus(tx, event.NodeID, ServiceResting, event.Seq, payload.RestartCount)

	case EventSubtreeSpliced:
		var payload splicedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applySpliceView(tx, payload, event.Seq)

	case EventNodeClaimed:
		var payload claimPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return replayUpdate(tx, event.NodeID, `
			UPDATE nodes
			SET status = ?, owner = ?, claim_token = ?, attempt = attempt + 1, updated_seq = ?
			WHERE id = ?`, Claimed, payload.Owner, payload.Token, event.Seq, event.NodeID)

	case EventNodeStarted:
		var payload claimPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return replayUpdate(tx, event.NodeID, `
			UPDATE nodes
			SET status = ?, owner = ?, claim_token = ?, started_at = ?, updated_seq = ?
			WHERE id = ?`, Running, payload.Owner, payload.Token,
			formatTime(event.Time), event.Seq, event.NodeID)

	case EventNodeCompleted:
		var payload completePayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		if err := replayUpdate(tx, event.NodeID, `
			UPDATE nodes
			SET status = ?, owner = ?, claim_token = ?, summary = ?, finished_at = ?, updated_seq = ?
			WHERE id = ?`, Done, payload.Owner, payload.Token, payload.Summary,
			formatTime(event.Time), event.Seq, event.NodeID); err != nil {
			return err
		}
		return refreshGraphFTS(tx, event.NodeID)

	case EventNodeFailed:
		var payload failPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return replayUpdate(tx, event.NodeID, `
			UPDATE nodes
			SET status = ?, owner = ?, claim_token = ?, error = ?, finished_at = ?, updated_seq = ?
			WHERE id = ?`, Failed, payload.Owner, payload.Token, payload.Message,
			formatTime(event.Time), event.Seq, event.NodeID)

	case EventNodeReleased:
		var payload releasePayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return replayUpdate(tx, event.NodeID, `
			UPDATE nodes
			SET status = ?, owner = '', claim_token = ?, started_at = NULL, updated_seq = ?
			WHERE id = ?`, Pending, payload.NextToken, event.Seq, event.NodeID)

	case EventSubtreeFolded:
		var payload foldPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		pointers, err := json.Marshal(payload.Pointers)
		if err != nil {
			return err
		}
		return applyFoldView(tx, event.NodeID, payload.Digest, string(pointers), event.Seq)

	case EventEdgeAdded:
		var payload edgeAddedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyEdgeAddedView(tx, payload.From, payload.To, payload.Kind, event.Seq)

	case EventEdgeRemoved:
		var payload edgeRemovedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyEdgeRemovedView(tx, payload.From, payload.To, payload.Kind)

	case EventNodeAmended:
		var payload nodeAmendedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyNodeAmendedView(tx, event.NodeID, payload.Brief, payload.Title, event.Seq)

	case EventNodeReparented:
		var payload nodeReparentedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyNodeReparentedView(tx, event.NodeID, payload.Parent, event.Seq)

	case EventNodeCancelled:
		var payload nodeCancelledPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyNodeCancelledView(tx, event.NodeID, payload.Reason, payload.Partial, event.Seq, formatTime(event.Time))

	case EventNodeCancelRequested:
		if err := decodeNodeControlPayload(event.Payload); err != nil {
			return err
		}
		return applyNodeCancelRequestedView(tx, event.NodeID, event.Seq)

	case EventNodeHeld, EventNodeResumed:
		if err := decodeNodeControlPayload(event.Payload); err != nil {
			return err
		}
		return applyNodeHoldView(tx, event.NodeID, event.Kind == EventNodeHeld, event.Seq)

	case EventNodePriorityChanged:
		var payload nodePriorityPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyNodePriorityView(tx, event.NodeID, payload.Priority, event.Seq)

	case EventNodeWorkerChanged:
		var payload nodeWorkerPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyNodeWorkerView(tx, event.NodeID, payload.Subharness, event.Seq)

	case EventNodeRan:
		var payload nodeRanPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyNodeRanView(tx, event.NodeID, payload.Subharness, event.Seq)

	case EventNodeModelChanged:
		var payload nodeModelPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyNodeModelView(tx, event.NodeID, payload, event.Seq)

	case EventMessagePosted:
		var payload messagePayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyMessageView(tx, payload, event.Seq, event.Time)

	case EventSessionOpened:
		// A room minted before its first message is journal-native like every
		// other projection here: the sessions table is dropped above and this
		// arm is what puts an empty room back. Without it a rebuild would
		// silently delete every conversation nobody had got around to speaking
		// in — the exact rooms a thread switcher creates.
		var payload sessionOpenedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applySessionOpened(tx, payload, event.Time)

	case EventSessionRenamed:
		// A room's title is journal-native the same way its birth is: Rebuild
		// drops the sessions table above, so replay is the only thing that puts
		// a rename back. It runs in journal order after whichever open or
		// message minted the row, so the row it targets is always there.
		var payload sessionRenamedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applySessionRenamed(tx, payload)

	case EventSessionDiscarded:
		// A room taken back replays as taken back. Without this arm a rebuild
		// would resurrect every empty room the reap has ever removed, which is
		// the whole reason the reap journals instead of deleting quietly.
		var payload sessionDiscardedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applySessionDiscarded(tx, payload)

	case EventCommandRequested:
		var payload commandPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyCommandView(tx, payload, event.Seq, event.Time)

	case EventCommandResolved:
		var payload commandResolvedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyCommandResolution(tx, payload, event.Seq)

	case EventSeenTouched:
		// Seen watermarks are journal-native. Rebuild validates their payload;
		// LastSeen reads the newest event directly.
		var payload seenPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		if strings.TrimSpace(payload.Surface) == "" ||
			(payload.State != SeenAttached && payload.State != SeenDetached) {
			return fmt.Errorf("invalid seen watermark")
		}
		return nil

	case EventAgentQuestionQueued:
		var payload agentQuestionPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyAgentQuestionView(tx, payload, event.Seq, event.Time)

	case EventAgentQuestionSurfaced:
		var payload agentQuestionSurfacedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyAgentQuestionSurfaced(tx, payload, event.Seq, event.Time)

	case EventAgentQuestionResolved:
		var payload agentQuestionResolvedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyAgentQuestionResolution(tx, payload, event.Seq, event.Time)

	case EventUsageRecorded:
		var payload NodeUsage
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyUsageView(tx, payload, event.Seq, event.Time)

	case EventTurnUsageRecorded:
		var payload turnUsagePayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyTurnUsageView(tx, payload, event.Seq, event.Time)

	case EventTranscriptRecorded:
		var payload transcriptPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyTranscriptView(tx, payload, event.Seq, event.Time)

	case EventSurpriseRecorded:
		var payload NodeSurprise
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applySurpriseView(tx, payload, event.Seq, event.Time)

	case EventSelfReceipt:
		var payload SelfReceipt
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applySelfReceiptView(tx, payload, event.Seq, event.Time)

	case EventSelfInquiryRetired:
		var payload SelfInquiryRetirement
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applySelfInquiryRetirement(tx, payload, event.Seq)

	case EventRailRaised:
		// Rail raises have no materialized view: their event timestamps define
		// "today", so replay only validates the policy record.
		var payload RailAdjustment
		return json.Unmarshal(event.Payload, &payload)

	case EventTaskCeilingSet:
		var payload TaskCeiling
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyTaskCeilingView(tx, payload, event.Seq, event.Time)

	case EventRoleBindingSet:
		var payload RoleBinding
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyRoleBindingView(tx, payload, event.Seq, event.Time)

	case EventTaskRailAsked:
		// The ask has no materialized view: its own sequence is the marker, and
		// replay only validates that the record decodes.
		var payload TaskRailAsk
		return json.Unmarshal(event.Payload, &payload)

	case EventOverrunDeferred:
		var payload DeferredOverrun
		return json.Unmarshal(event.Payload, &payload)

	case EventOverrunEvidence:
		// A straggler comparison has no materialized view — it was diagnosis,
		// and nothing writes them any more — but a payload that no longer
		// decodes should fail here rather than go quiet in an audit.
		var payload OverrunEvidence
		return json.Unmarshal(event.Payload, &payload)

	case EventOverrunResumed:
		// Deferred continuations are journal-native; replay validates both sides
		// while PendingOverruns derives their current state from event order.
		var payload overrunResumed
		return json.Unmarshal(event.Payload, &payload)

	case EventDeliveryGate:
		// Gate evidence is journal-native and has no materialized view. Decode it
		// during reconstruction so a corrupt payload still fails loudly.
		var payload DeliveryGate
		return json.Unmarshal(event.Payload, &payload)

	case EventCraftForged:
		// A forged way of working lives in the craft repository, so there is
		// nothing here to rebuild — but the announcement is read off this
		// interval, and a payload that no longer decodes should fail here rather
		// than go quiet in a digest.
		var payload CraftForged
		return json.Unmarshal(event.Payload, &payload)

	case EventFactLearned:
		var payload factPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyFactView(tx, payload, event.Seq, event.Time)

	case EventFactActivated:
		var payload factActivatedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyFactActivation(tx, payload)

	case EventFactSuperseded:
		var payload factSupersededPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyFactSupersession(tx, payload, event.Seq)

	case EventFactInjected:
		var payload factInjectionPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return replayFactInjection(tx, event.NodeID, payload)

	case EventFactQuarantined:
		var payload factStatusPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		if !validFactChangeOrigin(payload.Origin) {
			return fmt.Errorf("invalid fact quarantine origin %q", payload.Origin)
		}
		return applyFactQuarantine(tx, payload, event.Seq)

	case EventFactRestored:
		var payload factStatusPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		if !validFactChangeOrigin(payload.Origin) {
			return fmt.Errorf("invalid fact restoration origin %q", payload.Origin)
		}
		return applyFactRestore(tx, payload, event.Seq)

	case EventQuestionStatusChanged:
		var payload questionStatusPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyQuestionStatus(tx, payload, event.Seq)

	case EventQuestionPracticeStarted:
		var payload questionPracticeStarted
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyQuestionPracticeStarted(tx, payload, event.Seq)

	case EventQuestionPracticeCompleted:
		var payload questionPracticeCompleted
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyQuestionPracticeCompleted(tx, payload, event.Seq)

	case EventMemoryReset:
		_, err := tx.Exec(`DELETE FROM memories WHERE owner<>?`, OwnerMachine)
		return err

	case EventMemoryAdd:
		var payload memoryPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		payload.Owner = ownerForReplay(payload)
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM memories WHERE id = ?`, payload.ID).Scan(&exists); err != nil {
			return err
		}
		if exists != 0 {
			// ALREADY HERE. A re-applied remote add replays as the skip the
			// fold made of it, so a journal that carries remote history
			// rebuilds to exactly the fold's outcome.
			return nil
		}
		return applyMemoryAdd(tx, payload, event.Seq)

	case EventMemoryUpdate:
		var payload memoryUpdatePayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyMemoryUpdate(tx, payload, event.Seq)

	case EventMemorySupersede:
		var payload memorySupersedePayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyMemorySupersede(tx, payload, event.Seq)

	case EventMemoryForget:
		var payload memoryForgetPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyMemoryForget(tx, payload, event.Seq)

	case EventMemoryRestore:
		var payload memoryRestorePayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyMemoryRestore(tx, payload, event.Seq)

	case EventMemoryRehomed:
		// A RE-HOME IS A PERMISSION CHANGE TO THE ROW, so the replay must
		// reproduce it — a rebuild that dropped the move would hand the row
		// back to quarantine on every rebuild.
		return applyMemoryRehomed(tx, event.Payload, event.Seq)

	case EventMemoryMoved:
		// A MOVE IS A PERMISSION CHANGE TO THE ROW, replayed for the reason a
		// re-home is.
		var payload memoryMovedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyMemoryMoved(tx, payload, event.Seq)

	case EventMemoryInteraction:
		var p memoryInteraction
		if err := json.Unmarshal(event.Payload, &p); err != nil {
			return err
		}
		return applyMemoryInteraction(tx, p, event.Seq)
	case EventMemorySkipped, EventMemoryWriteFailed:
		// Observability events: they name what a device went through and touch
		// no view. Durable in the journal, a no-op in the views.
		return nil

	case EventScopeAliased:
		var payload scopeAliasedPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyScopeAlias(tx, payload, event.Seq)

	case EventRetrospectiveCheckpointed:
		var payload retrospectiveCheckpointPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyRetrospectiveCheckpoint(tx, payload, event.Seq, event.Time)

	case EventResidentWatermarked:
		var payload residentWatermarkPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyResidentWatermark(tx, payload, event.Seq, event.Time)

	case EventAssumedWithDefault:
		var payload assumedWithDefaultPayload
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		if payload.Category == "" || strings.TrimSpace(payload.Default) == "" {
			return fmt.Errorf("invalid assumed-with-default event")
		}
		return nil

	case EventPlanGraph:
		// A journaled plan has no materialized view on purpose — it is read by
		// node id, the newest event is the answer, and the event itself remains
		// the source of truth on rebuild. Validating the payload rather than
		// falling through to the silent default is what keeps that a stated
		// boundary instead of an accident nobody would notice.
		var payload PlanGraph
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		if len(payload.Graph) == 0 {
			return fmt.Errorf("invalid plan-graph event")
		}
		return nil

	case EventParameterChanged:
		var payload ParameterChange
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return err
		}
		return applyParameterChange(tx, payload, event.Seq)

	default:
		// The journal is expected to gain accounting and artifact events that do
		// not affect the materialized views. Unknown kinds therefore remain
		// durable but are intentionally a no-op during reconstruction.
		//
		// SO DO THE MEMORY EVENTS THIS BUILD NO LONGER WRITES: the ranking
		// snapshots, the always flag and the contextual evidence, outcome and
		// impact rows. They stay in the journal and change no view.
		//
		// THE v1 SCHEDULER'S EVENTS LAND HERE NOW. Charters, their wakes,
		// sentinel checks, firings, tenure and the standing-watch decisions
		// were journaled by machinery that has been removed (see
		// the implementation), and the one table they built is
		// no longer read by anything, so an old journal that holds them
		// rebuilds everything else exactly as it did and simply leaves them
		// where they are.
		return nil
	}
}

func replayUpdate(tx *sql.Tx, nodeID, statement string, args ...any) error {
	result, err := tx.Exec(statement, args...)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return fmt.Errorf("event targets missing node %q", nodeID)
	}
	return nil
}
