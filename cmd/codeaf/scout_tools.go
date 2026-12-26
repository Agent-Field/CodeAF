package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/exec/bare"
	"github.com/Agent-Field/codeaf/internal/gitpolicy"
)

const scoutOutputBytes = 32 << 10

func scoutTools(dir string) []bare.Tool {
	tools := append(bare.LocalSearchTools(dir), bare.Tool{
		Name: "read", Description: "Read numbered lines from a workspace file. offset starts at 1, limit is a line count.",
		Schema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"offset":{"type":"integer","minimum":1},"limit":{"type":"integer","minimum":1}},"required":["path"],"additionalProperties":false}`),
		Execute: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
			var p struct {
				Path          string
				Offset, Limit int
			}
			if err := json.Unmarshal(args, &p); err != nil {
				return err.Error(), true, nil
			}
			file, err := scoutFile(dir, p.Path)
			if err != nil {
				return err.Error(), true, nil
			}
			defer file.Close()
			scan := bufio.NewScanner(file)
			scan.Buffer(nil, 4<<20)
			var out strings.Builder
			start := max(1, p.Offset)
			for n := 1; ctx.Err() == nil && scan.Scan(); n++ {
				if n < start {
					continue
				}
				fmt.Fprintf(&out, "%d: %s\n", n, scan.Text())
				if out.Len() > scoutOutputBytes {
					return out.String()[:scoutOutputBytes] + "\n[truncated]", false, nil
				}
				if p.Limit > 0 && n-start+1 >= p.Limit {
					break
				}
			}
			if err := scan.Err(); err != nil {
				return err.Error(), true, nil
			}
			return out.String(), false, nil
		},
	})
	if _, err := exec.LookPath("git"); err == nil {
		tools = append(tools, bare.Tool{
			Name: "git", Description: "Read local Git history or index. revision defaults to HEAD. diff compares the index against revision. grep searches the index for a literal pattern. blame requires path.",
			Schema: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string","enum":["log","show","diff","grep","blame","ls-files","branch -a","rev-parse"]},"revision":{"type":"string"},"path":{"type":"string"},"pattern":{"type":"string"}},"required":["command"],"additionalProperties":false}`),
			Execute: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
				argv, err := scoutGitArgs(args)
				if err != nil {
					return err.Error(), true, nil
				}
				return scoutGit(ctx, dir, argv)
			},
		})
	}
	return tools
}

func scoutDefinitions(tools []bare.Tool) []ai.ToolDefinition {
	var defs []ai.ToolDefinition
	for _, tool := range tools {
		fn := ai.ToolFunction{Name: tool.Name, Description: tool.Description}
		if err := json.Unmarshal(tool.Schema, &fn.Parameters); err != nil {
			panic(err)
		}
		defs = append(defs, ai.ToolDefinition{Type: "function", Function: fn})
	}
	return defs
}

func scoutRunTool(ctx context.Context, tools []bare.Tool, call ai.ToolCall) string {
	for _, tool := range tools {
		if call.Function.Name == tool.Name {
			text, _, err := tool.Execute(ctx, json.RawMessage(call.Function.Arguments))
			if err != nil {
				return err.Error()
			}
			return text
		}
	}
	return "Tool unavailable. Use only the listed reading tools."
}

var scoutRevision = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_./~^-]*$`)

// Construct the argument vector here. Even a reading command can otherwise
// accept options that write a file or invoke an external program.
func scoutGitArgs(raw json.RawMessage) ([]string, error) {
	var p struct{ Command, Revision, Path, Pattern string }
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, err
	}
	if p.Revision == "" {
		p.Revision = "HEAD"
	}
	if !scoutRevision.MatchString(p.Revision) || p.Path != "" && !filepath.IsLocal(p.Path) {
		return nil, fmt.Errorf("use a local path and a revision without flags")
	}
	var args []string
	// Read the index or a commit, so worktree conversion filters never run.
	switch p.Command {
	case "log", "show":
		args = []string{p.Command, "--no-ext-diff", "--no-textconv", "--no-show-signature", "--format=short", "--ignore-submodules=all", "-n20", p.Revision}
	case "diff":
		args = []string{"diff", "--cached", "--no-ext-diff", "--no-textconv", "--ignore-submodules=all", p.Revision}
	case "grep":
		if p.Pattern == "" {
			return nil, fmt.Errorf("grep needs a pattern")
		}
		args = []string{"grep", "--cached", "--no-textconv", "-nIF", "-e", p.Pattern}
	case "blame":
		if p.Path == "" {
			return nil, fmt.Errorf("blame needs a path")
		}
		args = []string{"blame", "--no-textconv", p.Revision}
	case "ls-files":
		args = []string{"ls-files"}
	case "branch -a":
		return []string{"branch", "-a", "--no-color"}, nil
	case "rev-parse":
		return []string{"rev-parse", "--verify", p.Revision}, nil
	default:
		return nil, fmt.Errorf("unknown git reading command")
	}
	args = append(args, "--")
	if p.Path != "" {
		args = append(args, p.Path)
	}
	return args, nil
}

func scoutGit(ctx context.Context, dir string, args []string) (string, bool, error) {
	opts := gitpolicy.WithoutAutoMaintenance("--no-pager", "--literal-pathspecs", "--no-replace-objects", "-c", "core.fsmonitor=false", "-c", "log.showSignature=false", "-c", "submodule.recurse=false")
	cmd := exec.CommandContext(ctx, "git", append(opts, args...)...)
	cmd.Dir = dir
	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(v), "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", true, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return "", true, err
	}
	data, readErr := io.ReadAll(io.LimitReader(pipe, scoutOutputBytes+1))
	pipe.Close()
	err = cmd.Wait()
	if readErr != nil {
		return "", true, readErr
	}
	if len(data) > scoutOutputBytes {
		return string(data[:scoutOutputBytes]) + "\n[truncated]", false, nil
	}
	if err != nil && len(data) == 0 {
		return "", true, err
	}
	return string(data), err != nil, nil
}
