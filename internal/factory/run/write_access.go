package run

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/client"
)

// CheckWriteAccess refuses work that can write on a job without permission.
func CheckWriteAccess(it factory.Item, step string) error {
	if it.RefusesWrite() {
		reason := ""
		if it.Tier == "" && it.Failure != nil && strings.HasPrefix(it.Failure.Detail, factory.AuthorAccessUnknownPrefix) {
			reason = it.Failure.Detail
		}
		return WriteAccessRefusal{Step: step, Reason: reason}
	}
	return nil
}

func (r *Runner) allowWrite(ctx context.Context, it factory.Item, st factory.Stage) error {
	if !st.CanWrite() {
		return nil
	}
	if err := CheckWriteAccess(it, st.Name); err != nil {
		return err
	}
	if check, ok := r.publishChecks.Load(it.ID); ok {
		checkNow := check.(func(context.Context) error)
		var err error
		if it.Merging != nil && it.Merging.State == factory.MergeMerging {
			// A human confirmed a specific review. Never carry that decision
			// through a permission outage or a delayed automatic retry.
			checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			err = checkNow(checkCtx)
			if err == nil {
				err = checkCtx.Err()
			}
		} else {
			err = r.waitPublishCheck(ctx, it.ID, checkNow)
		}
		if err != nil && err.Error() == refuseStrangerWrite {
			return WriteAccessRefusal{Step: st.Name}
		}
		return err
	}
	return nil
}

// publishHoldLimit is how long a write waits for a Stop check the factory
// cannot answer before it gives the write up, as it did before it waited.
var publishHoldLimit = 10 * time.Minute

// waitPublishCheck holds the boundary, not a paid round. The worker keeps
// renewing independently and cancels this context when the lease is lost.
// A factory that renews the lease but never answers the check would hold the
// work for good, so the wait ends after publishHoldLimit. The words are the
// same on every path that writes (a publication, a round, a landing): each
// says its own way to try again.
func (r *Runner) waitPublishCheck(ctx context.Context, id int, check func(context.Context) error) error {
	delay := 100 * time.Millisecond
	noted := false
	started := time.Now()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := check(ctx)
		if !errors.Is(err, client.ErrPublishCheckUnavailable) {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Never keep a row lock across a network retry: Stop and the worker's
		// reporter must be able to change the mirror while this boundary waits.
		it, readErr := r.opts.Store.Get(id)
		if readErr != nil {
			return readErr
		}
		if err := factory.CheckPersonStop(it); err != nil {
			return err
		}
		if !noted {
			if err := r.opts.Store.Annotate(id, func(cur *factory.Item) error {
				loopSay(cur, r.now(), "said", loopFirstLine(err.Error()))
				return nil
			}); err != nil {
				return err
			}
			noted = true
		}
		if time.Since(started) >= publishHoldLimit {
			cause := strings.TrimPrefix(err.Error(), client.ErrPublishCheckUnavailable.Error()+": ")
			return fmt.Errorf("the factory did not confirm Stop for %s, so nothing was written: %s", publishHoldLimit, cause)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		delay = min(2*delay, time.Second)
	}
}

// RefuseWrite saves the reason while leaving the job's run and spending intact.
func RefuseWrite(it *factory.Item, step string, now time.Time) error {
	err := CheckWriteAccess(*it, step)
	var refused WriteAccessRefusal
	if errors.As(err, &refused) {
		factory.StampFailure(it, refused.Failure(*it, now))
	}
	return err
}

func (r *Runner) refuseWrite(id int, step string) error {
	it, err := r.opts.Store.Get(id)
	if err != nil {
		return err
	}
	if CheckWriteAccess(it, step) == nil {
		return nil
	}
	var refusal error
	err = r.opts.Store.Update(id, func(it *factory.Item) error {
		refusal = RefuseWrite(it, step, r.now())
		return nil
	})
	if err != nil {
		return err
	}
	return refusal
}

// CheckJobChat checks permission before opening a manager turn.
func (r *Runner) CheckJobChat(ctx context.Context, it factory.Item) error {
	if err := r.opts.Store.CheckJobTeamExecution(it, ""); err != nil {
		return err
	}
	return r.allowWrite(ctx, it, factory.Stage{Name: "chat", Kind: factory.StageChat})
}
