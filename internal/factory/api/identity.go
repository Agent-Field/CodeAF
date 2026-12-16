package api

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/tokens"
)

// ReasonGitHubExpired tells the app to start GitHub sign-in again.
const ReasonGitHubExpired = "github_expired"

// AuthFailure is a refused sign-in; the reason is independent of its wording.
type AuthFailure struct {
	Factory   Factory `json:"factory"`
	Error     string  `json:"error"`
	Reason    string  `json:"reason"`
	RequestID string  `json:"request_id"`
}

// Profile is the GitHub identity checked at sign-in, never a client claim.
type Profile = tokens.Profile

// Me describes this caller. machines are that handle's own; another person's
// machine is not listed here.
type Me struct {
	Factory       Factory `json:"factory"`
	CodeafVersion string  `json:"codeaf_version"`
	Contract      int     `json:"contract"`
	Profile
	Mode      string   `json:"mode"`
	Operator  bool     `json:"operator"`
	Runners   []Runner `json:"runners"`
	SessionID string   `json:"session_id"`
	// RunnerSessionBinding means a runner may attach with this session as its authority.
	RunnerSessionBinding bool `json:"runner_session_binding,omitempty"`
	// PersonalFallback is advertised only for a valid team session on a
	// server that enforces organization-first dispatch.
	PersonalFallback bool `json:"personal_fallback,omitempty"`
	// GitHubSignedIn is asserted only by the serving factory, and only when the
	// authenticated credential carries a GitHub-verified profile; a password
	// or passkey person is false, and SignInKind says they signed in. A session_ or
	// tok_ id alone proves nothing; an older server omits the field, so absent
	// means false and no other field may promote it.
	GitHubSignedIn bool `json:"github_signed_in"`
	// GitHubSignInAvailable and InviteAvailable are the serving factory's own
	// statement of what it is configured to do, never a guess from a role, an
	// id or a mode. The first: GitHub device sign-in is configured (a client
	// id is set). The second: an invitation can be made AND redeemed, which
	// takes that client and a tokens file to keep the invitation in. An older
	// factory omits both, and absent means false.
	GitHubSignInAvailable bool            `json:"github_sign_in_available,omitempty"`
	InviteAvailable       bool            `json:"invite_available,omitempty"`
	Machines              []Machine       `json:"machines"`
	TakesUnassigned       map[string]bool `json:"takes_unassigned"`
	Access                string          `json:"access"`
	PollingEvery          string          `json:"polling_every,omitempty"`
	ServedBy              string          `json:"served_by"`
	// Teams are the ids of the organization's teams this person is in. An
	// older server omits it; this one always sends a list.
	Teams []string `json:"teams"`
	// SignInKind is how this caller signed in: "password", "passkey" or "github".
	// Absent for a key or a script, and from a server older than passwords.
	SignInKind string `json:"sign_in_kind,omitempty"`
}

// Device describes the code to enter on GitHub and the opaque code to poll here.
type Device struct {
	Factory         Factory `json:"factory"`
	DeviceCode      string  `json:"device_code"`
	UserCode        string  `json:"user_code"`
	VerificationURI string  `json:"verification_uri"`
	Interval        int     `json:"interval"`
	ExpiresIn       int     `json:"expires_in"`
}

// DevicePoll exchanges a code issued to this caller only.
type DevicePoll struct {
	DeviceCode string `json:"device_code"`
}

// SignedIn returns a factory credential, never the GitHub access token.
type SignedIn struct {
	Factory     Factory `json:"factory"`
	AccessToken string  `json:"access_token"`
	TokenType   string  `json:"token_type"`
	ExpiresIn   int     `json:"expires_in"`
	Me          Me      `json:"me"`
}

// Member is one GitHub person who has signed in. Sessions is how many of
// their sign-ins are still live, not a list of those sign-ins.
type Member struct {
	Handle    string    `json:"handle"`
	Name      string    `json:"name"`
	AvatarURL string    `json:"avatar_url"`
	JoinedAt  time.Time `json:"joined_at"`
	LastSeen  time.Time `json:"last_seen"`
	Sessions  int       `json:"sessions"`
	// Kind is "password" or "github": how this person signs in.
	Kind string `json:"kind,omitempty"`
}

// Members is `GET /v1/members`.
type Members struct {
	Factory Factory  `json:"factory"`
	Members []Member `json:"members"`
}

// Session is one sign-in of the caller. Device is the label captured then.
type Session struct {
	ID     string `json:"id"`
	Device string `json:"device"`
	// OS is the operating system the device label names (macos, windows,
	// linux, ios, android, chromeos), or absent when it does not say.
	OS       string    `json:"os,omitempty"`
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"last_seen"`
	Current  bool      `json:"current"`
}

// Sessions is `GET /v1/me/sessions`.
type Sessions struct {
	Factory  Factory   `json:"factory"`
	Sessions []Session `json:"sessions"`
}

// SignedOut is `POST /v1/me/sessions/signout-others`.
type SignedOut struct {
	Factory   Factory `json:"factory"`
	SignedOut int     `json:"signed_out"`
}

// PasswordSignIn is POST /v1/auth/password. The password is never kept,
// logged or answered.
type PasswordSignIn struct {
	Username string `json:"username"`
	Password string `json:"password"`
	// Device is the trusted-device secret this machine was handed at an
	// earlier right password, if it has one (PasswordSignedIn.DeviceToken).
	Device string `json:"device,omitempty"`
	// WantDevice asks for a device token when Device is not a trusted one.
	// A client asks only when it can keep the token (in a secure store);
	// without it none is made, so machines that keep nothing never fill a
	// person's devices.
	WantDevice bool `json:"want_device,omitempty"`
}

// PasswordChanged answers a password change: the changing machine's new
// trusted-device secret, since every older one ended with the old password.
type PasswordChanged struct {
	DeviceToken string `json:"device_token,omitempty"`
}

// PasswordChange is POST /v1/me/password, made while signed in.
type PasswordChange struct {
	Current string `json:"current"`
	New     string `json:"new"`
	// WantDevice asks for this machine's new device token (PasswordSignIn).
	WantDevice bool `json:"want_device,omitempty"`
}

// PasswordPerson is who a password sign-in signed in.
type PasswordPerson struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
}

// PasswordSignedIn answers a password sign-in: a session credential, as the
// device flow's SignedIn carries one, its end, and who it is.
type PasswordSignedIn struct {
	Factory     Factory        `json:"factory"`
	AccessToken string         `json:"access_token"`
	TokenType   string         `json:"token_type"`
	ExpiresIn   int            `json:"expires_in"`
	ExpiresAt   time.Time      `json:"expires_at"`
	Person      PasswordPerson `json:"person"`
	Me          Me             `json:"me"`
	// DeviceToken is a new trusted-device secret for this machine to keep
	// and present with its next password sign-in; empty when the one it
	// presented is still good.
	DeviceToken string `json:"device_token,omitempty"`
}
