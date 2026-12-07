package appwire

import "strings"

// CheckoutReadQuery identifies a displayed checkout row in its repository.
// Revision is mandatory and has the same status semantics as checkout.diff.
type CheckoutReadQuery struct {
	CheckoutPathQuery
	Repo string `json:"repo"`
}

// CheckoutReadResult is the whole UTF-8 working file. Oversize or binary
// content is refused instead of returning a partial or lossy file.
type CheckoutReadResult struct {
	Repo     string `json:"repo"`
	Revision string `json:"revision"`
	Path     string `json:"path"`
	Text     string `json:"text"`
}

type CheckoutFileReader interface {
	CheckoutRead(CheckoutReadQuery) (CheckoutReadResult, error)
}

func init() {
	methods["checkout.read"] = typed(func(e Engine, p CheckoutReadQuery) (*CheckoutReadResult, error) {
		r, ok := e.(CheckoutFileReader)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve checkout.read")
		}
		if err := checkoutPathParams(p.CheckoutPathQuery, "checkout.read"); err != nil {
			return nil, err
		}
		if p.Revision == "" || strings.TrimSpace(p.Repo) == "" || len(p.Repo) > CheckoutPathMax {
			return nil, Errorf(CodeBadParams, "checkout.read needs the displayed repository and revision")
		}
		got, err := r.CheckoutRead(p)
		return &got, err
	})
}
