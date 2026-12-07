package session

import (
	"errors"
	"strconv"
)

var ErrConsentBatchChanged = errors.New("the pending approval batch changed")

// ResolveConsentBatch claims one whole pending consent batch. The receipt
// must be saved before any waiter is released, so a failed write leaves every
// decision pending. The callback must not call back into this Agent.
func (a *Agent) ResolveConsentBatch(batch string, answers []Answer, save func() error) error {
	if len(a.discussionQuestions()) != 0 {
		return ErrConsentBatchChanged
	}
	a.mu.Lock()
	questions, waits, decisions, err := a.checkConsentBatchLocked(batch, answers)
	if err == nil {
		err = save()
	}
	if err != nil {
		a.mu.Unlock()
		return err
	}
	for _, q := range questions {
		a.claimQuestionLocked(QuestionConsent, q.Token(), false)
		delete(a.consent, q.ID)
	}
	a.mu.Unlock()

	for i, answer := range answers {
		q := questions[i]
		answer = withoutSecretWords(q, answer)
		a.recordDecision(decisionRecordOf(q, answer))
		a.rememberPersonCardAnswer(q, answer)
		a.emitQuestion(EventQuestionAnswered, q, &answer)
	}
	for i, wait := range waits {
		wait <- decisions[i]
	}
	a.nudgePresence()
	return nil
}

func (a *Agent) checkConsentBatchLocked(batch string, answers []Answer) ([]Question, []chan consentAnswer, []consentAnswer, error) {
	if a.closed || batch == "" || len(answers) == 0 {
		return nil, nil, nil, ErrConsentBatchChanged
	}
	pending := 0
	for _, q := range a.questionWords {
		if q.Kind == QuestionConsent && q.Batch == batch && a.consent[q.ID] != nil {
			pending++
		}
	}
	if pending != len(answers) {
		return nil, nil, nil, ErrConsentBatchChanged
	}
	questions := make([]Question, 0, pending)
	waits := make([]chan consentAnswer, 0, pending)
	decisions := make([]consentAnswer, 0, pending)
	seen := make(map[uint64]bool, pending)
	for _, answer := range answers {
		q, ok := a.claimQuestionLocked(QuestionConsent, strconv.FormatUint(answer.ID, 10), true)
		wait := a.consent[answer.ID]
		action, valid := AnswerFromKey(QuestionConsent, answer.FirstKey())
		if !ok || q.Batch != batch || wait == nil || seen[q.ID] || !valid ||
			ConsentScopeOf(action, answer) != ConsentOnce || answer.Remote || q.SecretAnswer() {
			return nil, nil, nil, ErrConsentBatchChanged
		}
		seen[q.ID] = true
		questions = append(questions, q)
		waits = append(waits, wait)
		decisions = append(decisions, consentAnswer{allow: action.Allow, scope: ConsentOnce})
	}
	return questions, waits, decisions, nil
}
