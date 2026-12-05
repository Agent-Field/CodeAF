package catalog

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestContract1And7OllamaRefreshAndRecall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"flint:latest","context_length":32000},{"id":"flint","context_length":16000},{"id":"hf.co/user/repo:latest"},{"id":"nested:latest:latest"}]}`)
	}))
	defer server.Close()
	options := Options{Source: "ollama", BaseURL: server.URL + "/v1", Dir: t.TempDir()}
	fresh, err := Refresh(t.Context(), options)
	if err != nil {
		t.Fatal(err)
	}
	for _, rows := range [][]Model{fresh.ModelsNow(), Recall(options).ModelsNow()} {
		if len(rows) != 3 || rows[0].ID != "flint" || rows[0].ContextLength != 32000 || rows[1].ID != "hf.co/user/repo" || rows[2].ID != "nested" {
			t.Fatalf("refresh or recalled rows = %+v", rows)
		}
	}
}

func TestContract4And5RememberedListingIDs(t *testing.T) {
	for _, tt := range []struct {
		source string
		want   []string
	}{
		{"ollama", []string{"flint", "qwen3:8b", "hf.co/user/repo"}},
		{"custom", []string{"flint:latest", "qwen3:8b", "hf.co/user/repo:latest"}},
		{"openrouter", []string{"flint:latest", "qwen3:8b", "hf.co/user/repo:latest"}},
	} {
		t.Run(tt.source, func(t *testing.T) {
			options := Options{Source: tt.source, BaseURL: "http://localhost:11434/v1", Dir: t.TempDir()}
			rows := []Model{{ID: "flint:latest", ContextLength: 32000, Parameters: []string{"tools"}}, {ID: "qwen3:8b"}, {ID: "hf.co/user/repo:latest"}}
			legacy, err := json.Marshal(cache{Source: options.Source, Base: options.BaseURL, FetchedAt: time.Now(), Models: rows})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(CacheFile(options), legacy, 0o600); err != nil {
				t.Fatal(err)
			}
			any, ok := decodeCacheAny(legacy)
			if !ok {
				t.Fatal("could not decode an existing cache")
			}
			check := func(got []Model) {
				t.Helper()
				var ids []string
				for _, row := range got {
					ids = append(ids, row.ID)
				}
				if !reflect.DeepEqual(ids, tt.want) {
					t.Fatalf("remembered ids = %v, want %v", ids, tt.want)
				}
			}
			check(any.Models)
			remembered := Recall(options)
			check(remembered.ModelsNow())
			if got := remembered.ContextLength("flint:latest"); got != 32000 {
				t.Fatalf("context for the saved id = %d", got)
			}
			if supported, known := remembered.SupportsParameter("flint:latest", "tools"); !supported || !known {
				t.Fatalf("tool support for the saved id = %v, %v", supported, known)
			}
			if err := Remember(options, rows); err != nil {
				t.Fatal(err)
			}
			check(Recall(options).ModelsNow())
		})
	}
}
