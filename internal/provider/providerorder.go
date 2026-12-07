package provider

import "context"

// providerOrder is a caller's own ranking of a router's machines for its calls:
// the router tries them in this order, and falls back past them only when the
// caller allowed it.
type providerOrder struct {
	order          []string
	allowFallbacks bool
}

type providerOrderKey struct{}

// WithProviderOrder ranks the router's machines for every call made under ctx.
// It is for a caller that measures one fixed set of machines (a prompt eval);
// the ledger's own ranking is otherwise the client's. A base that carries no
// provider object sends none whatever this says, and the client's retry and
// refusal hands still strike machines from it.
func WithProviderOrder(ctx context.Context, order []string, allowFallbacks bool) context.Context {
	if len(order) == 0 {
		return ctx
	}
	return context.WithValue(ctx, providerOrderKey{}, providerOrder{order: append([]string(nil), order...), allowFallbacks: allowFallbacks})
}

func providerOrderFrom(ctx context.Context) *providerOrder {
	if got, ok := ctx.Value(providerOrderKey{}).(providerOrder); ok {
		return &got
	}
	return nil
}

// withCallerOrder puts the caller's ranking on prefs, replacing the ledger's.
func (c *Client) withCallerOrder(prefs *providerPrefs, knobs callKnobs) *providerPrefs {
	if knobs.order == nil || !c.carriesPreferences() {
		return prefs
	}
	ranked := providerPrefs{}
	if prefs != nil {
		ranked = *prefs
	}
	ranked.Order = append([]string(nil), knobs.order.order...)
	fallbacks := knobs.order.allowFallbacks
	ranked.AllowFallbacks = &fallbacks
	return &ranked
}
