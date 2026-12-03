package provider

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/jobctx"
)

// FactoryJobHeader names the Factory job a model call is made for: the job its
// context names ([jobctx.With]). The organization's Factory runner calls the
// organization's model door with its own service access, so the door cannot
// tell from the credential which job a call belongs to; the runner names it
// here, and the door books the call to that job and holds it to the job's
// budget and caps. Only the door is told.
const FactoryJobHeader = "X-Codeaf-Factory-Job"

// FactoryModelDoorPath is where the organization's model door answers
// (api.FactoryModelPath). The job is named to the door alone, never to a
// provider.
const FactoryModelDoorPath = "/v1/factory/model"

func applyFactoryJob(request *http.Request) {
	if !strings.Contains(request.URL.Path, FactoryModelDoorPath+"/") {
		return
	}
	if job := jobctx.Of(request.Context()); job > 0 {
		request.Header.Set(FactoryJobHeader, strconv.Itoa(job))
	}
}
