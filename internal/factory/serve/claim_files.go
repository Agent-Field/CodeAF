package serve

import (
	"errors"
	"io"
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A CLAIM'S FILES ─────────────────────────────────────────────────────────
//
// A step's claim may name the files its evidence produced ([factory.ClaimFile]).
// The runner keeps their bytes on its own machine, and its worker hands each
// one over here, under the lease, before the report that names it: the
// report alone is bounded to 1 MiB and a screenshot is not. A report's file
// this factory was never handed is not kept on the job
// ([factory.KeepHeldClaimFiles]), so a reader is never shown one that cannot
// open. A reader opens one at GET /v1/jobs/{id}/files/{file}, under the job
// read's own rule.

// putWorkerClaimFile is PUT /v1/workers/leases/{lease}/claim-files/{file}:
// one claim file's bytes, kept with the lease's job under their own sha256.
// Bytes that are not their id are refused, so nothing is kept under a name
// it does not have.
func (h *Handler) putWorkerClaimFile(w http.ResponseWriter, r *http.Request) {
	if !h.workerReady(w) {
		return
	}
	held, err := h.workers.desk.ReportLease(r.PathValue("lease"), requestWorker(r).ID)
	if h.workerError(w, err) {
		return
	}
	id := r.PathValue("file")
	if !factory.ValidClaimFileID(id) {
		h.fail(w, http.StatusBadRequest, "a claim file is named by the sha256 of its bytes, in hex")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, factory.ClaimFileMost))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			h.fail(w, http.StatusRequestEntityTooLarge, "a claim file is at most "+factory.ClaimFileMostWords)
		} else {
			h.fail(w, http.StatusUnprocessableEntity, "could not read the claim file")
		}
		return
	}
	if factory.DescribeClaimFile("", data).ID != id {
		h.fail(w, http.StatusBadRequest, "these bytes are not the claim file they are sent as")
		return
	}
	if err := h.config.Store.PutClaimFile(held.Job, id, data); h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, struct {
		Factory api.Factory `json:"factory"`
	}{h.factory})
}

// keepHeldClaimFiles keeps on a worker's report only the claim files job
// holds the bytes of.
func (h *Handler) keepHeldClaimFiles(job int, report *factory.RunReport) {
	if h.config.Store == nil {
		return
	}
	factory.KeepHeldClaimFiles(report, func(id string) bool { return h.config.Store.HasClaimFile(job, id) })
}

// claimFile is GET /v1/jobs/{id}/files/{file}: one file a claim of the job
// names, with its bytes. IT IS THE JOB'S OWN READ ([Handler.findJob]), and it
// reads only a file the job's claims name: any other id, and a job the
// caller may not see, is not_found.
func (h *Handler) claimFile(w http.ResponseWriter, r *http.Request) {
	it, ok := h.findJob(w, r)
	if !ok {
		return
	}
	file, named := claimFileOf(it, r.PathValue("file"))
	if !named || h.config.Store == nil {
		h.fail(w, http.StatusNotFound, "this job's claims name no such file")
		return
	}
	data, found, err := h.config.Store.ClaimFileData(it.ID, file.ID)
	if h.failed(w, err) {
		return
	}
	if !found {
		h.fail(w, http.StatusNotFound, "this job's claims name no such file")
		return
	}
	h.write(w, http.StatusOK, struct {
		Factory api.Factory `json:"factory"`
		api.ClaimFileData
	}{h.factory, api.ClaimFileData{Name: file.Name, Media: file.Media, Size: int64(len(data)), Data: data}})
}

// claimFileOf is the file of the job's claims whose id is id: on its proof,
// its policy, or a step's last report.
func claimFileOf(it factory.Item, id string) (factory.ClaimFile, bool) {
	if !factory.ValidClaimFileID(id) {
		return factory.ClaimFile{}, false
	}
	lists := [][]factory.Claim{it.Proof, it.Policy}
	if it.Stream != nil {
		for _, ph := range it.Stream.Phases {
			if ph.Result != nil {
				lists = append(lists, ph.Result.Claims)
			}
		}
	}
	for _, claims := range lists {
		for _, c := range claims {
			for _, f := range c.Files {
				if f.ID == id {
					return f, true
				}
			}
		}
	}
	return factory.ClaimFile{}, false
}
