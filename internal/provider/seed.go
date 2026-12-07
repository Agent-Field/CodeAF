package provider

import "context"

type seedContextKey struct{}

// WithSeed asks the endpoint to sample with this seed. It is for a caller that
// must be able to repeat an answer — a judge scoring at temperature 0 — and it
// is carried beside the request rather than in it because the SDK's request
// has no field for it. A call that asks for none sends none.
func WithSeed(ctx context.Context, seed int64) context.Context {
	return context.WithValue(ctx, seedContextKey{}, seed)
}

// seedFrom is the seed the call asked for, nil when it asked for none.
func seedFrom(ctx context.Context) *int64 {
	if seed, ok := ctx.Value(seedContextKey{}).(int64); ok {
		return &seed
	}
	return nil
}
