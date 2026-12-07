package appwire

import (
	"net/http"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureAfiTurnEffects = "afi_turn_effects"

// FeatureAfiResultAnchors says Afi's results carry their causes: turn.tool
// ends name the source items a call acted on (causes), Afi reply entries and
// automation runs carry their text with cause markers removed plus anchors
// where each caused sentence ends, runs list their acting calls (results), and
// organization turn effects carry causes and action.
const FeatureAfiResultAnchors = "afi_result_anchors"

type afiTurnParams struct {
	OrgConn
	WS   string `json:"ws"`
	Chat string `json:"chat"`
	Turn string `json:"turn"`
}

func (p afiTurnParams) path(action string) (string, error) {
	path, err := orgWorkstreamPath(p.WS)
	if err != nil {
		return "", err
	}
	turn, err := orgSegment("turn", p.Turn)
	if err != nil {
		return "", err
	}
	path += "/agent/turns/" + url.PathEscape(turn) + "/" + action
	if p.Chat != "" {
		path += "?" + url.Values{"chat": {p.Chat}}.Encode()
	}
	return path, nil
}

func init() {
	const effects = "afi.turn.effects"
	methods[effects] = orgMethod[afiTurnParams, api.TurnEffects](effects, func(p afiTurnParams) (OrgRequest, error) {
		path, err := p.path("effects")
		return OrgRequest{Method: http.MethodGet, Path: path}, err
	})
	const undo = "afi.turn.undo"
	type undoParams struct {
		afiTurnParams
		api.TurnUndo
	}
	methods[undo] = orgMethod[undoParams, api.TurnUndoResult](undo, func(p undoParams) (OrgRequest, error) {
		path, err := p.path("undo")
		return OrgRequest{Method: http.MethodPost, Path: path, Body: p.TurnUndo}, err
	})
}
