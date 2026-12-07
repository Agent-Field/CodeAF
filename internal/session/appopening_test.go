package session

import (
	"encoding/json"
	"strings"
	"testing"
)

func appDoor() *clientToolsFakeDoor {
	return &clientToolsFakeDoor{version: 1, sets: []ClientToolSet{{ID: "afi.app", Instructions: "You are Afi in the app.",
		Tools: []ClientTool{{Name: "work_project", Description: "Draft a project card.", InputSchema: json.RawMessage(`{"type":"object"}`), Category: ActionCreate}}}}}
}

// An app that brings its own tools introduces the assistant to the person
// itself, so the page under it opens without a name of its own; every other
// conversation's page opens exactly as before, and a child of an app
// conversation, which loses the app's tools, gets the ordinary opening back.
func TestAnAppConversationOpensWithoutTheEnginesName(t *testing.T) {
	plain := renderSystem(Config{profile: profileFull})
	if !strings.HasPrefix(plain, "You are codeaf: a working colleague in a conversation.") {
		t.Fatalf("a conversation with no app changed its opening:\n%.300s", plain)
	}
	app := renderSystem(Config{ClientTools: appDoor(), profile: profileFull})
	opening := app[:strings.Index(app, "\n\n")]
	if strings.Contains(opening, "You are codeaf") || strings.Contains(opening, "colleague") {
		t.Fatalf("an app conversation still opens with the engine's own name:\n%s", opening)
	}
	if !strings.Contains(opening, "app") {
		t.Fatalf("the app opening does not say the app introduces the assistant:\n%s", opening)
	}
	// Since 06411d0bd6 the app opening carries the cause-marker rule as its
	// second paragraph; the page after the whole opening is the engine's own.
	if !strings.HasPrefix(app, appOpening) {
		t.Fatalf("the app page does not open with the app opening and its cause-marker rule:\n%.600s", app)
	}
	if rest := app[len(appOpening):]; !strings.Contains(plain, strings.SplitN(rest, "\n## Tools from the app", 2)[0][:2000]) {
		t.Fatal("the app page changed more than its opening")
	}
	if child := clientToolsWithoutSections(app); !strings.HasPrefix(child, "You are codeaf: a working colleague in a conversation.") {
		t.Fatalf("a child of an app conversation kept the app opening:\n%.300s", child)
	}
}

// The engine's opening is found, and swapped for the app's and back, on a page
// checked out with Windows line endings: there the blank line after the first
// paragraph is CRLF CRLF, and the package once panicked at start-up because
// only LF LF was looked for. The opening stays the page's own bytes, so the
// swap round trip must give the CRLF page back exactly.
func TestTheEnginesOpeningEndsAtTheFirstBlankLineWhateverTheLineEndings(t *testing.T) {
	lf := systemPromptSource
	if got := firstParagraph(lf); got != engineOpening || strings.Contains(got, "\n\n") || !strings.HasPrefix(lf[len(got):], "\n\n") {
		t.Fatalf("the opening of the LF page = %q (engineOpening %q)", got, engineOpening)
	}

	crlf := strings.ReplaceAll(strings.ReplaceAll(lf, "\r\n", "\n"), "\n", "\r\n")
	opening := firstParagraph(crlf)
	if opening == "" || !strings.HasPrefix(crlf, opening) || strings.Contains(opening, "\r\n\r\n") || !strings.HasPrefix(crlf[len(opening):], "\r\n\r\n") {
		t.Fatalf("the opening of the CRLF page does not end at its first blank line: %q", opening)
	}
	if want := strings.ReplaceAll(strings.ReplaceAll(engineOpening, "\r\n", "\n"), "\n", "\r\n"); opening != want {
		t.Fatalf("the CRLF page's opening = %q, want the same paragraph in the page's own line endings %q", opening, want)
	}
	swapped := strings.Replace(crlf, opening, appOpening, 1)
	if swapped == crlf || !strings.HasPrefix(swapped, appOpening) {
		t.Fatal("the app opening did not take the CRLF page's opening place")
	}
	if back := strings.Replace(swapped, appOpening, opening, 1); back != crlf {
		t.Fatal("swapping the app opening back did not return the CRLF page byte for byte")
	}

	for _, tc := range []struct{ name, page, want string }{
		{"no blank line is all opening", "one\ntwo", "one\ntwo"},
		{"empty page", "", ""},
		{"LF first", "a\n\nb\r\n\r\nc", "a"},
		{"CRLF first", "a\r\n\r\nb\n\nc", "a"},
		{"CRLF alone", "a\r\nb\r\n\r\nc", "a\r\nb"},
	} {
		if got := firstParagraph(tc.page); got != tc.want {
			t.Errorf("%s: firstParagraph(%q) = %q, want %q", tc.name, tc.page, got, tc.want)
		}
	}
}
