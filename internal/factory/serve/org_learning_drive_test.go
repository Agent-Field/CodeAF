package serve

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// Drive sync reads the operator's policy folder as text: Docs export as
// plain text, text files are read as they are, and PDFs, images and files
// too long to read whole are skipped rather than cut.
func TestOrgDriveInputsReadTheFolderAsText(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	folder := "1AbCdEfGhIjKlMnOp"
	long := strings.Repeat("x", orgDriveFileBytes+1)
	o.h.config.AfiSources = AfiSourceConfig{
		Key: strings.Repeat("ab", 32), GoogleID: "example", GoogleSecret: "fixture-app",
		HTTPClient: &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != "Bearer fixture-private" || r.URL.Host != "www.googleapis.com" {
				t.Fatal("wrong grant or host")
			}
			text := ""
			switch r.URL.Path {
			case "/drive/v3/files":
				if !strings.Contains(r.URL.Query().Get("q"), "'"+folder+"' in parents") {
					t.Fatal("listed outside the policy folder")
				}
				text = `{"files":[
{"id":"doc000000001","name":"Runbook","mimeType":"application/vnd.google-apps.document","modifiedTime":"2026-11-30T10:00:00Z"},
{"id":"txt000000001","name":"notes.md","mimeType":"text/markdown","modifiedTime":"2026-11-29T10:00:00Z"},
{"id":"pdf000000001","name":"scan.pdf","mimeType":"application/pdf"},
{"id":"big000000001","name":"huge.txt","mimeType":"text/plain"}]}`
			case "/drive/v3/files/doc000000001/export":
				if r.URL.Query().Get("mimeType") != "text/plain" {
					t.Fatal("doc not exported as text")
				}
				text = "Retry webhooks for 72 hours."
			case "/drive/v3/files/txt000000001":
				text = "# Notes\nDeploys go out on Tuesdays."
			case "/drive/v3/files/big000000001":
				text = long
			default:
				t.Fatalf("unexpected read %s", r.URL.Path)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(text))}, nil
		})},
	}
	cfg, _ := o.h.afiOAuthConfig(orgDriveSource)
	if _, err := o.h.saveAfiGrant("santosh", orgDriveSource, "", 0, &store.AfiSourceToken{Access: "fixture-private"}, cfg.Scopes); err != nil {
		t.Fatal(err)
	}
	inputs, err := o.h.orgDriveInputs(context.Background(), "santosh", folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 2 || inputs[0].Name != "Runbook" || inputs[0].Text != "Retry webhooks for 72 hours." || inputs[1].Name != "notes.md" {
		t.Fatalf("drive inputs: %+v", inputs)
	}
	if _, err := o.h.orgDriveInputs(context.Background(), "santosh", "../etc"); err == nil {
		t.Fatal("a malformed folder id must be refused")
	}
}
