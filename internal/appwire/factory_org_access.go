package appwire

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── WHO MAY DO WHAT ON AN ORGANIZATION'S SERVER ────────────────────────────
//
// An organization keeps one access policy (factory/serve access_policy.go): the
// named roles, what each kind of thing starts as, who may share, and what the
// operator and agents may do. Any signed-in member reads it; only the
// operator changes it. Beside it, every workstream, canvas and chat lists the
// people, teams and organization that hold a role on it, and a person who may
// share it adds or removes one. Share is not move: a share never changes where
// a thing lives, a move changes where and so who reaches it.
//
//	factory.org_policy          OrgConn                 -> the policy            GET    /v1/org/policy
//	factory.org_policy_set      OrgPolicySetParams      -> the saved policy      PUT    /v1/org/policy (operator)
//	factory.org_resource        OrgResourceParams       -> the resource          GET    /v1/resources/{kind}/{id} (my_role, my_verbs)
//	factory.org_grants          OrgResourceParams       -> {resource, grants[]}  GET    /v1/resources/{kind}/{id}/grants
//	factory.org_grant_add       OrgGrantParams          -> the grant             POST   /v1/resources/{kind}/{id}/grants
//	factory.org_grant_preview   OrgGrantParams          -> {gains, loses, ...}   POST   /v1/resources/{kind}/{id}/grants/preview
//	factory.org_grant_remove    OrgGrantRemoveParams    -> {}                    DELETE /v1/resources/{kind}/{id}/grants/{grant}
//	factory.org_access_batch    OrgAccessBatchParams    -> {added, removed}      POST   /v1/resources/{kind}/{id}/grants/batch
//	factory.org_transcript      OrgTranscriptParams     -> the transcript        GET    /v1/resources/{kind}/{id}/transcript
//	factory.org_move            OrgMoveParams           -> {resource, dropped}   POST   /v1/resources/{kind}/{id}/move
//
// THE APP NEVER CHOOSES A PATH. Each method is one request whose path is built
// here from ids checked as one segment, and whose body is the fields the
// server's route takes and nothing else. The server decides every question
// of who may do what; the wire adds no rule of its own.
//
// An engine that serves them says "org_access" in hello. factory.org_resource
// came later than the rest, so an engine that serves it says "org_resource"
// as well.

// FeatureOrgAccess is the hello word, exactly as the desk reads it.
const FeatureOrgAccess = "org_access"

// FeatureOrgAccessBatch is the hello word for factory.org_access_batch: one
// conditional write of grants and a workstream's shares that lands whole or
// not at all (api.FeatureOrgAccessBatch). A server that answers the route
// lists the same word in GET /v1/features; an older one answers 404.
const FeatureOrgAccessBatch = api.FeatureOrgAccessBatch

// FeatureOrgAccessExact is the hello word for the batch's newer
// expectations (api.FeatureOrgAccessExact): Exact, and a share expected on a
// canvas. An engine from before it decodes expect without Exact and would send
// the batch on without it, so a client sends either only where hello and the
// server's features both say this word.
const FeatureOrgAccessExact = api.FeatureOrgAccessExact

// FeatureOrgSharesExpect is the hello word for expect on
// factory.org_workstream_shares and factory.org_canvas_shares
// (api.FeatureOrgSharesExpect): the whole save held to grants on the item. An
// engine from before it drops expect on the way, so a client sends it only
// where hello and the server's features both say this word.
const FeatureOrgSharesExpect = api.FeatureOrgSharesExpect

// FeatureOrgAccessBatchLarge is the hello word for a batch whose remove, and
// each expectation's grants, are relayed up to api.AccessBatchRowsMost ids
// (api.FeatureOrgAccessBatchLarge). An engine from before it refuses more than
// 100.
const FeatureOrgAccessBatchLarge = api.FeatureOrgAccessBatchLarge

// FeatureOrgResource is the hello word for factory.org_resource: one
// resource read with the caller's own my_role and my_verbs on it. Only the
// engine's method is new: the server's route, my_verbs included, is as old as
// the grants beside it, so a server that answers those answers this.
const FeatureOrgResource = "org_resource"

// orgPolicyMost is the most a policy document may be, in bytes. A real one is
// a few kilobytes: a handful of roles and one row per kind of thing.
const orgPolicyMost = 64 << 10

// orgKindPattern is a kind of resource as the server names it.
var orgKindPattern = regexp.MustCompile(`^[a-z][a-z_]{0,31}$`)

// OrgPolicySetParams is the operator's new policy: the whole document the
// last read answered, edited, with the rev it was read at (a stale rev is
// refused so a policy is never saved over one nobody read).
type OrgPolicySetParams struct {
	OrgConn
	Policy json.RawMessage `json:"policy"`
}

// OrgResourceParams names one resource: a workstream, a canvas, a chat.
type OrgResourceParams struct {
	OrgConn
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// OrgTranscriptParams names a conversation and the last line the reader has.
type OrgTranscriptParams struct {
	OrgResourceParams
	Since int `json:"since,omitempty"`
}

// OrgGrantSubject is who a grant reaches: a person (by handle), a team (by id),
// a service (by id) or the whole organization (id "*").
type OrgGrantSubject struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// OrgGrantParams is a grant to add, or to preview without adding.
type OrgGrantParams struct {
	OrgResourceParams
	Subject OrgGrantSubject `json:"subject"`
	Role    string          `json:"role"`
	// ExpiresAt is when the grant lapses, in RFC 3339; empty never.
	ExpiresAt string `json:"expires_at,omitempty"`
	Note      string `json:"note,omitempty"`
}

// OrgGrantRemoveParams removes one grant from a resource.
type OrgGrantRemoveParams struct {
	OrgResourceParams
	Grant string `json:"grant"`
}

// OrgAccessBatchParams is one conditional access write on a resource
// (api.GrantBatch): what must still hold, the grants to add and remove, and
// on a workstream the shares of the subjects it names.
type OrgAccessBatchParams struct {
	OrgResourceParams
	Expect []api.GrantExpect `json:"expect,omitempty"`
	Add    []OrgGrantParams  `json:"add,omitempty"`
	Remove []string          `json:"remove,omitempty"`
	Shares []api.ShareSet    `json:"shares,omitempty"`
}

// orgAccessBatchMost is the most entries a batch carries in add, shares and
// expect, and a shares route in expect; the server refuses more.
const orgAccessBatchMost = api.AccessBatchMost

// orgAccessBatchRowsMost is the most grant ids a batch's remove, and each
// expectation's grants, carry. They name rows the item already holds, each
// once, so the server takes as many as the item has; this bound keeps one
// request well inside what the server reads (a grant id is 28 bytes).
const orgAccessBatchRowsMost = api.AccessBatchRowsMost

// OrgMoveParams moves a resource into another space; To is the id of the
// workstream, or of the caller's own space.
type OrgMoveParams struct {
	OrgResourceParams
	To           string `json:"to"`
	Include      string `json:"include,omitempty"`
	ExpectedFrom string `json:"expected_from,omitempty"`
	Rev          string `json:"rev,omitempty"`
}

func orgResourcePath(p OrgResourceParams) (string, error) {
	kind := strings.TrimSpace(p.Kind)
	if !orgKindPattern.MatchString(kind) {
		return "", Errorf(CodeBadParams, "kind is not a kind of thing this organization keeps")
	}
	id, err := orgSegment("id", p.ID)
	if err != nil {
		return "", err
	}
	return "/v1/resources/" + kind + "/" + url.PathEscape(id), nil
}

func orgGrantBody(p OrgGrantParams) (map[string]any, error) {
	subject := OrgGrantSubject{Kind: strings.TrimSpace(p.Subject.Kind), ID: strings.TrimSpace(p.Subject.ID)}
	if !orgKindPattern.MatchString(subject.Kind) {
		return nil, Errorf(CodeBadParams, "subject.kind is a person, a team, a service or org")
	}
	if subject.ID == "" || !plainText(subject.ID, 128) {
		return nil, Errorf(CodeBadParams, "subject.id is not an id this organization gave")
	}
	role := strings.TrimSpace(p.Role)
	if role == "" || !plainText(role, 64) {
		return nil, Errorf(CodeBadParams, "role is required")
	}
	body := map[string]any{"subject": subject, "role": role}
	if at := strings.TrimSpace(p.ExpiresAt); at != "" {
		body["expires_at"] = at
	}
	if note := strings.TrimSpace(p.Note); note != "" {
		if len(note) > 500 || !plainText(note, 500) {
			return nil, Errorf(CodeBadParams, "note is at most 500 bytes of plain text")
		}
		body["note"] = note
	}
	return body, nil
}

// orgGrantExpects checks the expectations a batch or a shares route is held
// to, and answers them with each subject trimmed: at most orgAccessBatchMost
// entries, each a subject this organization names, at most
// orgAccessBatchRowsMost grant ids, each one segment, and a share that is a
// role or "". Whether an entry may expect a share is the server's to say.
func orgGrantExpects(in []api.GrantExpect) ([]api.GrantExpect, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if len(in) > orgAccessBatchMost {
		return nil, Errorf(CodeBadParams, "expect names at most %d subjects", orgAccessBatchMost)
	}
	expect := make([]api.GrantExpect, 0, len(in))
	for _, e := range in {
		kind, id := strings.TrimSpace(e.Subject.Kind), strings.TrimSpace(e.Subject.ID)
		if !orgKindPattern.MatchString(kind) || id == "" || !plainText(id, 128) {
			return nil, Errorf(CodeBadParams, "expect.subject is a person, a team, a service or org")
		}
		if len(e.Grants) > orgAccessBatchRowsMost {
			return nil, Errorf(CodeBadParams, "an expectation names at most %d grants", orgAccessBatchRowsMost)
		}
		for _, g := range e.Grants {
			if _, err := orgSegment("expect.grants", g); err != nil {
				return nil, err
			}
		}
		if e.Share != nil && *e.Share != "" && !plainText(*e.Share, 64) {
			return nil, Errorf(CodeBadParams, "expect.share is a role or empty")
		}
		e.Subject.Kind, e.Subject.ID = kind, id
		expect = append(expect, e)
	}
	return expect, nil
}

func withFactoryOrgAccessFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(hello, FeatureOrgAccess)
		hello = withFeature(hello, FeatureOrgResource)
		hello = withFeature(hello, FeatureOrgAccessBatch)
		hello = withFeature(hello, FeatureOrgAccessExact)
		hello = withFeature(hello, FeatureOrgSharesExpect)
		hello = withFeature(hello, FeatureOrgAccessBatchLarge)
		hello = withFeature(hello, api.FeatureConversationShareList)
		hello = withFeature(hello, api.FeatureChatMoveOutputs)
	}
	return hello
}

func init() {
	methods["factory.org_policy"] = orgMethod[OrgConn, json.RawMessage]("factory.org_policy", func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/org/policy"}, nil
	})
	methods["factory.org_policy_set"] = orgMethod[OrgPolicySetParams, json.RawMessage]("factory.org_policy_set", func(p OrgPolicySetParams) (OrgRequest, error) {
		doc := bytes.TrimSpace(p.Policy)
		if len(doc) == 0 || doc[0] != '{' || len(doc) > orgPolicyMost || !json.Valid(doc) {
			return OrgRequest{}, Errorf(CodeBadParams, "policy is the policy document, a JSON object of at most 64 KB")
		}
		return OrgRequest{Method: http.MethodPut, Path: "/v1/org/policy", Body: json.RawMessage(doc)}, nil
	})
	methods["factory.org_resource"] = orgMethod[OrgResourceParams, json.RawMessage]("factory.org_resource", func(p OrgResourceParams) (OrgRequest, error) {
		path, err := orgResourcePath(p)
		return OrgRequest{Method: http.MethodGet, Path: path}, err
	})
	methods["factory.org_grants"] = orgMethod[OrgResourceParams, json.RawMessage]("factory.org_grants", func(p OrgResourceParams) (OrgRequest, error) {
		path, err := orgResourcePath(p)
		return OrgRequest{Method: http.MethodGet, Path: path + "/grants"}, err
	})
	methods["factory.org_grant_add"] = orgMethod[OrgGrantParams, json.RawMessage]("factory.org_grant_add", func(p OrgGrantParams) (OrgRequest, error) {
		path, err := orgResourcePath(p.OrgResourceParams)
		if err != nil {
			return OrgRequest{}, err
		}
		body, err := orgGrantBody(p)
		return OrgRequest{Method: http.MethodPost, Path: path + "/grants", Body: body}, err
	})
	methods["factory.org_grant_preview"] = orgMethod[OrgGrantParams, json.RawMessage]("factory.org_grant_preview", func(p OrgGrantParams) (OrgRequest, error) {
		path, err := orgResourcePath(p.OrgResourceParams)
		if err != nil {
			return OrgRequest{}, err
		}
		body, err := orgGrantBody(p)
		return OrgRequest{Method: http.MethodPost, Path: path + "/grants/preview", Body: body}, err
	})
	methods["factory.org_grant_remove"] = orgMethod[OrgGrantRemoveParams, json.RawMessage]("factory.org_grant_remove", func(p OrgGrantRemoveParams) (OrgRequest, error) {
		path, err := orgResourcePath(p.OrgResourceParams)
		if err != nil {
			return OrgRequest{}, err
		}
		grant, err := orgSegment("grant", p.Grant)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodDelete, Path: path + "/grants/" + url.PathEscape(grant)}, nil
	})
	methods["factory.org_access_batch"] = orgMethod[OrgAccessBatchParams, json.RawMessage]("factory.org_access_batch", func(p OrgAccessBatchParams) (OrgRequest, error) {
		path, err := orgResourcePath(p.OrgResourceParams)
		if err != nil {
			return OrgRequest{}, err
		}
		if len(p.Add) > orgAccessBatchMost || len(p.Shares) > orgAccessBatchMost {
			return OrgRequest{}, Errorf(CodeBadParams, "a batch adds at most %d grants and sets at most %d shares", orgAccessBatchMost, orgAccessBatchMost)
		}
		if len(p.Remove) > orgAccessBatchRowsMost {
			return OrgRequest{}, Errorf(CodeBadParams, "a batch removes at most %d grants", orgAccessBatchRowsMost)
		}
		body := map[string]any{}
		expect, err := orgGrantExpects(p.Expect)
		if err != nil {
			return OrgRequest{}, err
		}
		if len(expect) > 0 {
			body["expect"] = expect
		}
		if len(p.Add) > 0 {
			adds := make([]map[string]any, 0, len(p.Add))
			for _, a := range p.Add {
				add, err := orgGrantBody(a)
				if err != nil {
					return OrgRequest{}, err
				}
				adds = append(adds, add)
			}
			body["add"] = adds
		}
		if len(p.Remove) > 0 {
			for _, g := range p.Remove {
				if _, err := orgSegment("remove", g); err != nil {
					return OrgRequest{}, err
				}
			}
			body["remove"] = p.Remove
		}
		if len(p.Shares) > 0 {
			for _, s := range p.Shares {
				if (s.Kind != "person" && s.Kind != "team") || strings.TrimSpace(s.ID) == "" || !plainText(s.ID, 128) || (s.Role != "" && !plainText(s.Role, 64)) {
					return OrgRequest{}, Errorf(CodeBadParams, "shares are a person or team, by id, at a role or \"\"")
				}
			}
			body["shares"] = p.Shares
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/grants/batch", Body: body}, nil
	})
	methods["factory.org_transcript"] = orgMethod[OrgTranscriptParams, json.RawMessage]("factory.org_transcript", func(p OrgTranscriptParams) (OrgRequest, error) {
		path, err := orgResourcePath(p.OrgResourceParams)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Since < 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "since is the last seq you have")
		}
		path += "/transcript"
		if p.Since > 0 {
			path += "?since=" + strconv.Itoa(p.Since)
		}
		return OrgRequest{Method: http.MethodGet, Path: path}, nil
	})
	methods["factory.org_move"] = orgMethod[OrgMoveParams, json.RawMessage]("factory.org_move", func(p OrgMoveParams) (OrgRequest, error) {
		path, err := orgResourcePath(p.OrgResourceParams)
		if err != nil {
			return OrgRequest{}, err
		}
		to, err := orgSegment("to", p.To)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Include != "" || p.ExpectedFrom != "" || p.Rev != "" {
			if p.Kind != "chat" || (p.Include != api.MoveChatOnly && p.Include != api.MoveChatWithOutputs) || !validChatMoveRevision(p.Rev) {
				return OrgRequest{}, Errorf(CodeBadParams, "a guarded chat move needs include, expected_from, and the preview rev")
			}
			from, err := orgSegment("expected_from", p.ExpectedFrom)
			if err != nil {
				return OrgRequest{}, err
			}
			return OrgRequest{Method: http.MethodPost, Path: path + "/move", Body: api.ResourceMove{
				To: to, Include: p.Include, ExpectedFrom: from, Rev: p.Rev,
			}}, nil
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/move", Body: map[string]string{"to": to}}, nil
	})
}

var chatMoveRevision = regexp.MustCompile(`^[a-f0-9]{64}$`)

func validChatMoveRevision(rev string) bool { return chatMoveRevision.MatchString(rev) }

type chatMovePreviewParams struct {
	OrgConn
	ID string `json:"id"`
	To string `json:"to"`
}

type chatMoveUndoParams struct {
	OrgConn
	Token string `json:"token"`
}

func init() {
	const preview = "factory.org_chat_move_preview"
	methods[preview] = orgMethod[chatMovePreviewParams, api.ChatMovePreview](preview, func(p chatMovePreviewParams) (OrgRequest, error) {
		id, err := orgChatID(p.ID)
		if err != nil || id == "" {
			return OrgRequest{}, Errorf(CodeBadParams, "a chat id is required")
		}
		to, err := orgSegment("to", p.To)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodGet, Path: "/v1/resources/chat/" + id + "/move/preview?to=" + url.QueryEscape(to)}, nil
	})
	const undo = "factory.org_chat_move_undo"
	methods[undo] = orgMethod[chatMoveUndoParams, api.ChatMoveLocations](undo, func(p chatMoveUndoParams) (OrgRequest, error) {
		token, err := orgSegment("token", p.Token)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodPost, Path: "/v1/conversation-moves/undo", Body: api.ChatMoveUndo{Token: token}}, nil
	})
}
