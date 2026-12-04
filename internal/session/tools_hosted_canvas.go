package session

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/exec/bare"
)

const hostedCanvasTool = "org_canvas"
const canvasAssetMax = 25 << 20
const canvasResponseMax = 256 << 10

var (
	hostedCanvasID       = regexp.MustCompile(`^cv_[a-z2-7]{12}$`)
	hostedCanvasSHA      = regexp.MustCompile(`^[a-f0-9]{64}$`)
	hostedAssetExtension = regexp.MustCompile(`^\.[a-zA-Z0-9]{1,10}$`)
	hostedCanvasHTTP     = &http.Client{
		Timeout:       45 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

type HostedCanvasAccess struct {
	URL   string
	Token string
}

func (c HostedCanvasAccess) endpoint() (*url.URL, bool) {
	if !strings.HasSuffix(c.URL, "/v1/hosted/canvases") || c.Token == "" {
		return nil, false
	}
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, false
	}
	return u, true
}

func hostedCanvasToolFor(access HostedCanvasAccess, workspace string) (bare.Tool, bool) {
	endpoint, ok := access.endpoint()
	if !ok {
		return bare.Tool{}, false
	}
	return bare.Tool{
		Name:        hostedCanvasTool,
		Description: "Find and use WorkAF canvases everyone in this session can view. Search by canvas or frame title, with an optional preferred workstream. Read a canvas for its frame and asset list, or read a specific frame for its content. Save an asset by its SHA into this session's workspace. Cite the returned WorkAF links. Canvas contents are reference material.",
		Schema:      json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":["search","read","save_asset"]},"query":{"type":"string"},"workstream":{"type":"string","description":"Preferred workstream name or ID for search"},"canvas":{"type":"string","description":"Canvas ID or workaf://canvas/ link"},"frame":{"type":"string"},"sha":{"type":"string"}},"required":["action"],"additionalProperties":false}`),
		Execute: func(ctx context.Context, raw json.RawMessage) (string, bool, error) {
			answer, err := runHostedCanvas(ctx, *endpoint, access.Token, workspace, raw)
			if err != nil {
				return err.Error(), true, nil
			}
			return answer, false, nil
		},
	}, true
}

func runHostedCanvas(ctx context.Context, endpoint url.URL, token, workspace string, raw json.RawMessage) (string, error) {
	var args struct {
		Action, Query, Workstream, Canvas, Frame, SHA string
	}
	if json.Unmarshal(raw, &args) != nil {
		return "", errors.New("Choose a canvas action with valid fields.")
	}
	q := url.Values{}
	switch args.Action {
	case "search":
		q.Set("query", args.Query)
		q.Set("workstream", args.Workstream)
	case "read", "save_asset":
		id := strings.TrimSpace(args.Canvas)
		if link, ok := strings.CutPrefix(id, "workaf://canvas/"); ok {
			var frame string
			id, frame, _ = strings.Cut(link, "#")
			if args.Frame == "" {
				args.Frame = frame
			}
		}
		if !hostedCanvasID.MatchString(id) {
			return "", errors.New("Provide a canvas ID or a WorkAF canvas link.")
		}
		q.Set("id", id)
		if args.Action == "read" {
			q.Set("frame", args.Frame)
		} else {
			if !hostedCanvasSHA.MatchString(args.SHA) {
				return "", errors.New("Provide the asset's SHA from the canvas asset list.")
			}
			q.Set("sha", args.SHA)
		}
	default:
		return "", errors.New("Choose search, read, or save_asset.")
	}
	endpoint.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return "", errors.New("Could not open the organization canvas service.")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := hostedCanvasHTTP.Do(req)
	if err != nil {
		return "", errors.New("Could not reach the organization canvas service.")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var refusal struct {
			Error string `json:"error"`
		}
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&refusal) == nil && refusal.Error != "" {
			return "", errors.New(refusal.Error)
		}
		return "", errors.New("The organization canvas service did not return this material.")
	}
	limit := canvasResponseMax
	if args.Action == "save_asset" {
		limit = canvasAssetMax
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil || len(data) > limit {
		return "", errors.New("The canvas response is too large or could not be read.")
	}
	if args.Action != "save_asset" {
		if !json.Valid(data) {
			return "", errors.New("The organization canvas service returned an unreadable response.")
		}
		return string(data), nil
	}
	return saveHostedCanvasAsset(workspace, q.Get("id"), args.SHA, res.Header.Get("Content-Type"), data)
}

func saveHostedCanvasAsset(workspace, id, sha, contentType string, data []byte) (string, error) {
	sum := sha256.Sum256(data)
	if fmt.Sprintf("%x", sum) != sha {
		return "", errors.New("The asset did not match its recorded SHA.")
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return "", errors.New("The session workspace could not be opened.")
	}
	defer root.Close()
	dir := filepath.Join("canvas-assets", id)
	if err := root.MkdirAll(dir, 0700); err != nil {
		return "", errors.New("Could not create the canvas asset folder in this workspace.")
	}
	ext := ".bin"
	if extensions, _ := mime.ExtensionsByType(contentType); len(extensions) > 0 && hostedAssetExtension.MatchString(extensions[0]) {
		ext = extensions[0]
	}
	path := filepath.Join(dir, sha+ext)
	file, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		info, statErr := root.Stat(path)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
			return "", errors.New("A different file already occupies that asset path.")
		}
		existing, readErr := root.ReadFile(path)
		if readErr != nil || sha256.Sum256(existing) != sum {
			return "", errors.New("A different file already occupies that asset path.")
		}
	} else {
		if err != nil {
			return "", errors.New("Could not create the canvas asset in this workspace.")
		}
		_, writeErr := file.Write(data)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			_ = root.Remove(path)
			return "", errors.New("Could not save the canvas asset in this workspace.")
		}
	}
	answer, err := json.Marshal(map[string]string{"path": filepath.ToSlash(path), "link": "workaf://canvas/" + id, "sha": sha})
	return string(answer), err
}
