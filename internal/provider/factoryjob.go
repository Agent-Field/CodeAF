package provider

import (
	"context"
	"net/http"
	"strconv"
)

// FactoryJobHeader names the Factory job a model call is made for. The
// organization's Factory runner calls the organization's model door with its
// own service access, so the door cannot tell from the credential which job a
// call belongs to; the runner names it here, and the door books the call to
// that job and holds it to the job's budget and caps. Only the door reads it.
const FactoryJobHeader = "X-Codeaf-Factory-Job"

type factoryJobKey struct{}

// WithFactoryJob answers ctx naming the Factory job every model call made
// under it is for. A job of zero or less names none.
func WithFactoryJob(ctx context.Context, job int) context.Context {
	if job <= 0 {
		return ctx
	}
	return context.WithValue(ctx, factoryJobKey{}, job)
}

// FactoryJob is the job ctx names, 0 for none.
func FactoryJob(ctx context.Context) int {
	job, _ := ctx.Value(factoryJobKey{}).(int)
	return job
}

func applyFactoryJob(request *http.Request) {
	if job := FactoryJob(request.Context()); job > 0 {
		request.Header.Set(FactoryJobHeader, strconv.Itoa(job))
	}
}
