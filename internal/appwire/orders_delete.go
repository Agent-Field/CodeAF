package appwire

// FeatureOrdersDelete is the hello feature of an engine that serves
// orders.delete: an automation, whatever its state, taken away for good with
// its history. A surface offers Delete only against an engine that names it.
const FeatureOrdersDelete = "orders.delete"

// OrderDeleter is an engine whose orders can be deleted. It is asserted apart
// from [Orderer], so an engine that only keeps orders still serves them.
type OrderDeleter interface {
	DeleteOrder(id string) error
}

func withOrdersDeleteFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(OrderDeleter); ok {
		return withFeature(hello, FeatureOrdersDelete)
	}
	return hello
}

func init() {
	methods["orders.delete"] = typed(func(e Engine, p orderAt) (*Empty, error) {
		d, ok := e.(OrderDeleter)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve orders.delete")
		}
		if err := needID("orders.delete", p.ID); err != nil {
			return nil, err
		}
		return done(d.DeleteOrder(p.ID))
	})
}
