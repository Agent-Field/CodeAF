// Package jobctx carries the Factory job a piece of work is for on its
// context, so every model call made under it can name the job to the
// organization's model door (internal/provider's FactoryJobHeader). It has no
// dependencies, so any package that works on a job can tag its context.
package jobctx

import "context"

type key struct{}

// With answers ctx naming job as the Factory job everything under it is for.
// A job of zero or less names none and answers ctx unchanged.
func With(ctx context.Context, job int) context.Context {
	if job <= 0 {
		return ctx
	}
	return context.WithValue(ctx, key{}, job)
}

// Of is the job ctx names, 0 for none.
func Of(ctx context.Context) int {
	job, _ := ctx.Value(key{}).(int)
	return job
}
