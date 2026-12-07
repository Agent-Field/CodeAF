package connect

import (
	"context"
	"net/http"
	"strings"

	"golang.org/x/oauth2"
)

// The addresses Google answers on. They are variables rather than constants for
// one reason: a test points them at a server it started itself, so that every
// law in this package can be proved without a network and without an account.
// Nothing in the shipped program writes to them.
var (
	googleAuthURL     = "https://accounts.google.com/o/oauth2/auth"
	googleTokenURL    = "https://oauth2.googleapis.com/token"
	gmailBaseURL      = "https://gmail.googleapis.com/gmail/v1"
	googleCalendarURL = "https://www.googleapis.com/calendar/v3"
)

// google is the plug for a person's Google account, covering Gmail and
// Calendar behind one connection. Two services, one trip through the browser:
// nobody thinks of their mail and their calendar as two accounts to grant
// separately, and the permissions screen says plainly what is being asked for.
type google struct{}

func init() { Register(google{}) }

// googleScopes is the whole of what this plug asks a person for, in one place
// so that a screen, a stored connection and the request that goes out can never
// disagree about it.
//
// THE ASK IS THE LEAST PRIVILEGE THAT DOES THE WORK, and each line is one:
//
//   - gmail.readonly is the reading half of the mailbox: searching, opening a
//     message, the profile that names the mailbox, and the Inbox counts. Those
//     are every read this program makes of Gmail, and it makes no other.
//   - gmail.send is the sending half: it can send a message and nothing else. It
//     cannot read, list, label, trash or delete a thing.
//   - Not gmail.modify. Modify is the wide one: it also writes drafts and
//     changes labels, moves messages to the trash and marks them read, and this
//     program does none of that. Two narrow lines that say exactly what is done
//     are a better thing to put in front of a person than one wide line that
//     says more than is done. If a feature ever does need to change a mailbox,
//     the new permission is asked for then, with the reason, and not before.
//   - calendar.events is read and write on the events of a person's calendars.
//     It is not calendar, which also carries the calendars themselves: making
//     and deleting whole calendars and changing who they are shared with is
//     nothing this program does, so it is nothing this program asks for.
//
// A connection made before this narrowing holds gmail.modify instead of the
// first two. That one covers both of them, and [stored.covers] reads it so, so
// nobody who already signed in is sent back through the sign-in.
var googleScopes = []string{
	"https://www.googleapis.com/auth/gmail.readonly",
	"https://www.googleapis.com/auth/gmail.send",
	"https://www.googleapis.com/auth/calendar.events",
}

func (google) Service() Service {
	return Service{
		ID:   "google",
		Name: "Google",
		// Mail and a calendar are what a person's day is kept in, which is the
		// same shelf Coda and Monday sit on. It is filed like every other
		// service rather than left blank because a browser plug is not a
		// different KIND of thing on a menu — and an uncategorized row would
		// land under "other", which is a worse answer than a true one.
		Category: categoryProductivity,
		Blurb:    "Read and send Gmail; read and manage Calendar.",
		Auth:     AuthBrowser,
		Scopes:   append([]string(nil), googleScopes...),
	}
}

func (google) Endpoint() oauth2.Endpoint {
	return oauth2.Endpoint{
		AuthURL:  googleAuthURL,
		TokenURL: googleTokenURL,
	}
}

// AuthCodeOptions asks Google for the two things it will not give by default.
//
// GOOGLE ISSUES A REFRESH KEY ONLY ON A FRESH GRANT. Offline access alone is
// not enough: a person who has approved codeaf before is bounced straight back
// with an access key that expires in an hour and nothing to renew it with,
// which looks exactly like a successful connection until it silently stops
// working. Forcing the consent screen every time costs one extra click and
// makes the connection durable.
func (google) AuthCodeOptions() []oauth2.AuthCodeOption {
	return []oauth2.AuthCodeOption{
		oauth2.AccessTypeOffline,
		oauth2.SetAuthURLParam("prompt", "consent"),
	}
}

// Account asks Gmail whose mailbox this is. The answer is the address a person
// recognises, which is the only identity worth showing next to "Connected".
//
// Failure here is ordinary — a slow network, a service having a bad minute —
// and the caller is expected to keep the connection and store no account at
// all rather than fail a connection that otherwise worked.
func (google) Account(ctx context.Context, client *http.Client) (string, error) {
	var profile struct {
		EmailAddress string `json:"emailAddress"`
	}
	if err := getJSON(ctx, client, gmailBaseURL+"/users/me/profile", &profile); err != nil {
		return "", err
	}
	return strings.TrimSpace(profile.EmailAddress), nil
}
