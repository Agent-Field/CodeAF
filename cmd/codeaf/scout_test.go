package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/config"
)

func TestScoutReadOnly(t *testing.T) {
	if dir := os.Getenv("SCOUT_TEST_DIR"); dir != "" {
		scoutStubRun(t, dir)
		return
	}
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	gitT(t, dir, "init", "-q")
	write(t, filepath.Join(dir, "package.json"), `{"scripts":{"test":"echo ran > touched"}}`)
	write(t, filepath.Join(dir, "Cargo.toml"), "[workspace]\n")
	write(t, filepath.Join(dir, "src", "a.go"), "package a\nfunc Lookup() {}\n")
	write(t, filepath.Join(dir, "src", "b.go"), "package a\n")
	gitT(t, dir, "add", "package.json", "Cargo.toml", "src")
	gitT(t, dir, "commit", "-qm", "fixture")
	tree := func() map[string]string {
		files := map[string]string{}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			files[path] = ""
			if !d.IsDir() {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				files[path] = string(data)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	before := tree()
	// Go's test action log records directory reads, file opens and StartProcess
	// (as an open of the executable). Use a fresh test process to isolate it.
	home := t.TempDir()
	log := filepath.Join(home, "actions")
	child := exec.Command(os.Args[0], "-test.run=^TestScoutReadOnly$", "-test.testlogfile="+log)
	child.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "USERPROFILE=" + home, "TEMP=" + home, "TMP=" + home, "CODEAF_HOME=" + home, "CODEAF_PROFILE_DIR=" + home, "SCOUT_TEST_DIR=" + dir}
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	first, gitCalls := false, 0
	for _, row := range strings.Split(string(data), "\n") {
		if row == "stat scout-first-request" {
			first = true
		}
		name, ok := strings.CutPrefix(row, "open ")
		if !ok {
			continue
		}
		if !first && (name == dir || strings.HasPrefix(name, dir+string(filepath.Separator))) {
			t.Errorf("workspace opened before first request: %s", row)
		}
		if info, err := os.Stat(name); err == nil && info.Mode().IsRegular() && (info.Mode()&0111 != 0 || strings.HasSuffix(strings.ToLower(name), ".exe")) {
			if !strings.EqualFold(strings.TrimSuffix(filepath.Base(name), ".exe"), "git") {
				t.Errorf("unexpected executable opened: %s", name)
			}
			gitCalls++
		}
	}
	if !first || gitCalls != 1 {
		t.Errorf("first request %t, git calls %d", first, gitCalls)
	}
	if !reflect.DeepEqual(tree(), before) {
		t.Error("workspace contents changed, including ignored files or git metadata")
	}
	if got := gitT(t, dir, "status", "--porcelain"); got != "" {
		t.Errorf("status: %s", got)
	}
}

func scoutStubRun(t *testing.T, dir string) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		var req struct {
			Model    string
			Tools    []struct{ Function struct{ Name string } }
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Model != "local" {
			t.Errorf("model: %s", req.Model)
		}
		w.Header().Set("Content-Type", "application/json")
		calls++
		if calls == 1 {
			_, _ = os.Stat("scout-first-request")
			names := []string{}
			for _, tool := range req.Tools {
				names = append(names, tool.Function.Name)
			}
			slices.Sort(names)
			if strings.Join(names, ",") != "find,git,grep,ls,read" {
				t.Errorf("tools: %v", names)
			}
			fmt.Fprint(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[
    {"id":"a","type":"function","function":{"name":"grep","arguments":"{\"pattern\":\"Lookup\"}"}},
    {"id":"b","type":"function","function":{"name":"find","arguments":"{\"pattern\":\"*.go\"}"}},
    {"id":"c","type":"function","function":{"name":"ls","arguments":"{\"path\":\"src\"}"}},
    {"id":"d","type":"function","function":{"name":"read","arguments":"{\"path\":\"src/a.go\",\"offset\":2,\"limit\":1}"}},
    {"id":"e","type":"function","function":{"name":"git","arguments":"{\"command\":\"ls-files\"}"}},
    {"id":"f","type":"function","function":{"name":"sh","arguments":"{\"cmd\":\"echo bad > touched\"}"}}
   ]}}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`)
			return
		}
		var results []string
		for _, m := range req.Messages {
			if m.Role == "tool" {
				results = append(results, string(m.Content))
			}
		}
		for i, want := range []string{"Lookup", "b.go", "a.go", "Lookup", "Cargo.toml", "unavailable"} {
			if i >= len(results) || !strings.Contains(results[i], want) {
				t.Errorf("missing tool result %s in %v", want, results)
			}
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Lookup is in src/a.go:2."}}],"usage":{"prompt_tokens":20,"completion_tokens":5}}`)
	}))
	defer server.Close()
	if err := config.WriteSources(config.ProfileDir(), []config.PersistedSource{{ID: "ollama", Written: "ollama", Address: server.URL + "/v1", Order: 1}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code := scoutMain([]string{"Where is Lookup?", "--dir", dir, "--model", "ollama/local", "--json", "--timeout", "15s"}, &out)
	var got struct {
		OK                        bool
		Stop, Answer, Text, Model string
		Turns, Calls              int
		Tokens                    envelopeTokens
		Citations                 []scoutCitation
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || code != 0 || !got.OK || got.Stop != "done" ||
		got.Answer != "Lookup is in src/a.go:2." || got.Text != got.Answer || got.Model != "ollama/local" ||
		got.Turns != 2 || got.Calls != 2 || got.Tokens.In != 30 || got.Tokens.Out != 7 ||
		len(got.Citations) != 1 || !got.Citations[0].OK {
		t.Fatalf("code %d: %s (%v)", code, out.String(), err)
	}
}

func TestScoutGitAllowlist(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	gitT(t, dir, "init", "-q")
	write(t, filepath.Join(dir, "a.go"), "package a\n")
	gitT(t, dir, "add", "a.go")
	gitT(t, dir, "commit", "-qm", "fixture")
	for _, command := range []string{"log", "show", "diff", "grep", "blame", "ls-files", "branch -a", "rev-parse"} {
		args, err := scoutGitArgs([]byte(fmt.Sprintf(`{"command":%q,"path":"a.go","pattern":"package"}`, command)))
		if err != nil {
			t.Fatal(err)
		}
		out, failed, err := scoutGit(t.Context(), dir, args)
		if failed || err != nil || command != "diff" && out == "" {
			t.Errorf("%v: %s (%v)", args, out, err)
		}
	}
	for _, raw := range []string{
		`{"command":"branch"}`, `{"command":"pull"}`, `{"command":"log","revision":"--output=x"}`,
		`{"command":"diff","args":["--output=x"]}`, `{"command":"show","path":"../x"}`,
	} {
		if _, err := scoutGitArgs([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestScoutPathsStayLocal(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "child")
	write(t, filepath.Join(dir, "a.go"), "package a\n")
	write(t, filepath.Join(parent, "outside"), "private\n")
	paths := []string{"..", "../outside", filepath.Join(parent, "outside")}
	if os.Symlink(parent, filepath.Join(dir, "link")) == nil {
		paths = append(paths, "link", "link/outside")
	}
	for _, tool := range scoutTools(dir) {
		if tool.Name == "git" {
			continue
		}
		for _, p := range paths {
			raw, _ := json.Marshal(map[string]string{"path": p, "pattern": "private"})
			if out, failed, err := tool.Execute(t.Context(), raw); err == nil && !failed {
				t.Errorf("%s accepted %s: %s", tool.Name, p, out)
			}
		}
	}
}

func TestScoutRateLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"error":{"message":"rate limited","code":429}}`)
	}))
	defer server.Close()
	home := t.TempDir()
	t.Setenv("CODEAF_HOME", home)
	t.Setenv("CODEAF_PROFILE_DIR", home)
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	t.Setenv("CODEAF_BASE_URL", server.URL)
	var out bytes.Buffer
	if code := scoutMain([]string{"question", "--model", "z-ai/glm-5.3-flash", "--json", "--timeout", "10s"}, &out); code != 3 || !strings.Contains(out.String(), `"stop":"budget"`) {
		t.Fatalf("code %d: %s", code, out.String())
	}
}

func TestScoutStops(t *testing.T) {
	for _, tt := range []struct {
		stop         string
		code, status int
		body         string
	}{
		{"question", 4, 200, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Question: Which module?"}}]}`},
		{"turn-cap", 3, 200, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"ls","arguments":"{}"}}]}}]}`},
		{"budget", 3, 402, `{"error":{"message":"insufficient quota","code":402}}`},
		{"incomplete", 2, 401, `{"error":{"message":"unauthorized","code":401}}`},
	} {
		t.Run(tt.stop, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			home := t.TempDir()
			t.Setenv("CODEAF_HOME", home)
			t.Setenv("CODEAF_PROFILE_DIR", home)
			t.Setenv("OPENROUTER_API_KEY", "test-key")
			t.Setenv("CODEAF_BASE_URL", server.URL)
			var out bytes.Buffer
			code := scoutMain([]string{"question", "--model", "test/model", "--json", "--max-turns", "1", "--timeout", "10s"}, &out)
			if code != tt.code || !strings.Contains(out.String(), `"stop":"`+tt.stop+`"`) {
				t.Fatalf("exit %d: %s", code, out.String())
			}
		})
	}
}

func TestScoutAsksOnceForAnEmptyAnswer(t *testing.T) {
	for _, tt := range []struct {
		name   string
		bodies []string
		code   int
		stop   string
	}{
		{"answers after nudge", []string{"", "Lookup is in src/a.go:2."}, 0, "done"},
		{"empty twice", []string{"", ""}, 2, "incomplete"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				body := tt.bodies[min(calls, len(tt.bodies)-1)]
				calls++
				fmt.Fprintf(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":%q}}]}`, body)
			}))
			defer server.Close()
			home := t.TempDir()
			t.Setenv("CODEAF_HOME", home)
			t.Setenv("CODEAF_PROFILE_DIR", home)
			t.Setenv("OPENROUTER_API_KEY", "test-key")
			t.Setenv("CODEAF_BASE_URL", server.URL)
			var out bytes.Buffer
			code := scoutMain([]string{"question", "--dir", t.TempDir(), "--model", "test/model", "--json", "--max-turns", "4", "--timeout", "10s"}, &out)
			if code != tt.code || calls != 2 || !strings.Contains(out.String(), `"stop":"`+tt.stop+`"`) {
				t.Fatalf("exit %d after %d calls: %s", code, calls, out.String())
			}
		})
	}
}
