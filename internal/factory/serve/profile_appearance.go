package serve

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

var screenNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,38}$`)
var badgeHues = []int{20, 40, 65, 95, 125, 150, 170, 200, 240, 265, 285, 330}

type profileAppearanceReply struct {
	factory.ProfileAppearance
	Handle    string `json:"handle"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Operator  bool   `json:"operator"`
}

func (h *Handler) profileAppearance(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	session, ok := h.credential(r)
	if call, agent := agentCallOf(r); (agent && call.agent != "") || !ok || session.profile == nil || session.profile.Handle == "" {
		h.fail(w, http.StatusForbidden, "sign in as a person to edit your profile")
		return
	}
	who := session.profile
	handle := factory.NormalizeHandle(who.Handle)
	var appearance factory.ProfileAppearance
	if r.Method == http.MethodPut {
		if !h.decode(w, r, &appearance, false) {
			return
		}
		appearance.ScreenName = strings.TrimPrefix(strings.TrimSpace(appearance.ScreenName), "@")
		if !screenNamePattern.MatchString(appearance.ScreenName) {
			h.fail(w, http.StatusUnprocessableEntity, "use 1–39 letters, numbers, hyphens or underscores, starting with a letter or number")
			return
		}
		if appearance.BadgeHue == nil || !slices.Contains(badgeHues, *appearance.BadgeHue) {
			h.fail(w, http.StatusUnprocessableEntity, "choose one of the badge colours")
			return
		}
		reserved := []string{h.operatorLogin(r)}
		for _, member := range h.memberList() {
			reserved = append(reserved, member.Handle)
		}
		for _, token := range h.tokenRows() {
			if !token.Revoked && (token.Expires.IsZero() || h.now().Before(token.Expires)) && token.InvitedLogin != "" {
				reserved = append(reserved, token.InvitedLogin)
			}
		}
		err := h.config.Store.SetProfileAppearance(handle, appearance, reserved)
		if errors.Is(err, store.ErrScreenNameTaken) {
			h.fail(w, http.StatusConflict, err.Error())
			return
		}
		if h.failed(w, err) {
			return
		}
	} else {
		rows, err := h.config.Store.ProfileAppearances()
		if h.failed(w, err) {
			return
		}
		appearance = rows[handle]
	}
	h.write(w, http.StatusOK, profileAppearanceReply{appearance, handle, who.Name, who.AvatarURL, h.isOperator(r)})
}
