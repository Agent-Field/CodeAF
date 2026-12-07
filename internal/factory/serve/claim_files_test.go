package serve_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func (f *workerFixture) raw(t *testing.T, method, path, credential string, body []byte) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, f.server.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	if credential != "" {
		req.Header.Set("Authorization", "Bearer "+credential)
	}
	res, err := f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, data
}

// A CLAIM'S FILE TRAVELS WITH ITS REPORT: the worker hands the bytes over
// under the lease, the report names them, and a reader opens them from the
// job. A file the factory was never handed is not named on the job, so no
// reader is shown a file that cannot open.
func TestAClaimsFileIsHandedOverReportedAndRead(t *testing.T) {
	f := workerSetup(t)
	job := f.add(t, "sam")
	worker := f.attach(t, "sam")
	pulled := f.pull(t, worker)
	if !pulled.Job.ClaimFiles {
		t.Fatal("the pull does not admit claim files")
	}
	shot := []byte("\x89PNG\r\n\x1a\n not really a picture")
	held := factory.DescribeClaimFile("proof-live.png", shot)
	missing := factory.DescribeClaimFile("gone.log", []byte("never sent"))
	files := "/v1/workers/leases/" + pulled.Lease.ID + "/claim-files/"

	if code, body := f.raw(t, "PUT", files+held.ID, worker.Credential, []byte("other bytes")); code != http.StatusBadRequest {
		t.Fatalf("bytes that are not their id: %d %s", code, body)
	}
	if code, body := f.raw(t, "PUT", files+held.ID, worker.Credential, shot); code != http.StatusOK {
		t.Fatalf("hand-over: %d %s", code, body)
	}
	if code, _ := f.raw(t, "PUT", files+held.ID, "", shot); code != http.StatusUnauthorized && code != http.StatusForbidden {
		t.Fatalf("a hand-over without the lease's worker was taken: %d", code)
	}

	claim := factory.Claim{Text: "the slider bounces", OK: true, Evidence: "see the screenshot", Medium: "screenshot", Files: []factory.ClaimFile{held, missing}}
	report := api.FromRunReport(factory.RunReport{Stages: []factory.StageReport{{Name: "proof", State: factory.PhaseDone, Result: &factory.StageResult{Done: true, Claims: []factory.Claim{claim}}}}, Claims: []factory.Claim{claim}}, pulled.Job.ReportAdmits())
	f.request(t, "POST", "/v1/workers/leases/"+pulled.Lease.ID+"/report", worker.Credential, report, 200, nil)
	it, err := f.st.Get(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Proof) != 1 || len(it.Proof[0].Files) != 1 || it.Proof[0].Files[0] != held {
		t.Fatalf("job proof = %+v, want only the file handed over", it.Proof)
	}
	if got := it.Stream.Phases[0].Result.Claims[0].Files; len(got) != 1 || got[0] != held {
		t.Fatalf("step result files = %+v", got)
	}

	read := func(path string) (int, []byte) {
		t.Helper()
		res, err := http.Get(f.server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, data
	}
	code, body := read("/v1/jobs/" + strconv.Itoa(job.ID) + "/files/" + held.ID)
	if code != http.StatusOK {
		t.Fatalf("read: %d %s", code, body)
	}
	var got api.ClaimFileData
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "proof-live.png" || got.Media != held.Media || got.Size != int64(len(shot)) || !bytes.Equal(got.Data, shot) {
		t.Fatalf("read %+v", got)
	}
	for _, path := range []string{
		"/v1/jobs/" + strconv.Itoa(job.ID) + "/files/" + missing.ID,
		"/v1/jobs/" + strconv.Itoa(job.ID) + "/files/" + strings.Repeat("0", 64),
		"/v1/jobs/" + strconv.Itoa(job.ID) + "/files/..%2Fx",
		"/v1/jobs/999/files/" + held.ID,
	} {
		if code, body := read(path); code != http.StatusNotFound {
			t.Errorf("GET %s: %d %s, want 404", path, code, body)
		}
	}
}
