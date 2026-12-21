package main

// ── A RUNNER CHAT'S FOLDER WHEN THE DESK NAMES NONE ────────────────────────
//
// A desk older than org_chat_local_workspace sends a runner chat's turn with no
// folder at all ({id, chat, text, approval}), while this engine announces
// org_chat_local_turns and so answers it. Refusing a new chat with no folder
// would refuse every new runner chat such a desk starts, for good; running it
// in the home folder is what that word exists to stop. So a new chat with no
// folder gets the folder the newer desk proposes for the chat's project, made
// if it is missing, exactly as the desk makes it (crates/core's
// project_folder.rs and the window's state/projectFolder.ts):
//
//	<home>/WorkAF/Projects/<"Project-" + sha256 of the JSON pair [scope, project], hex, to 24 characters>
//
// where scope is the JSON triple [the window's home key, the connection, the
// signed-in handle] and the home key is "project#" + the FNV-1a of the engine
// home and its folder's identity (state/homeStorage.ts). The same project gets
// the same folder whichever desk opened its chat, and a person who updates the
// desk finds that project's chats where they left them. Every folder on the way
// is made private (0700) and none may be a link, so the folder can never be the
// home folder or lead out of it. A turn that cannot name its project (no engine
// home or no signed-in handle) gets a folder of its own chat's under the same
// projects folder instead. A desk that sends a folder keeps today's rules.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/home"
)

// orgLocalDefaultFolder makes and answers the folder a new runner chat runs in
// when its turn names none ([orgLocalTurnFolder]).
func orgLocalDefaultFolder(t appwire.OrgChatLocalTurn) (string, error) {
	user, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(user) {
		return "", appwire.Errorf(appwire.CodeConflict, "choose a local project folder before sending")
	}
	engineHome := strings.TrimSpace(home.Dir())
	part := orgLocalProjectPart(engineHome, orgLocalHomeIdentity(engineHome), strings.TrimSpace(t.Connection), t.Signer, strings.TrimSpace(t.ID))
	if part == "" {
		part = orgLocalChatPart(t)
	}
	folder := user
	for _, step := range []string{"WorkAF", "Projects", part} {
		folder = filepath.Join(folder, step)
		if err := orgLocalPrivateFolder(folder); err != nil {
			return "", appwire.Errorf(appwire.CodeConflict, "this computer cannot make this chat's folder %s (%v): choose a project folder and send again", folder, err)
		}
	}
	return folder, nil
}

// orgLocalTurnFolder is the folder a turn names, or for a new chat that names
// none, the one [orgLocalDefaultFolder] makes. A chat that runs already keeps
// its own ([orgLocalFolder]).
func orgLocalTurnFolder(t appwire.OrgChatLocalTurn, resumed bool) (string, error) {
	if resumed || strings.TrimSpace(t.Workspace) != "" {
		return t.Workspace, nil
	}
	return orgLocalDefaultFolder(t)
}

// orgLocalPrivateFolder makes dir private to this account when it is missing,
// and refuses one that is a link or not a folder, as the desk does
// (project_folder.rs): a link, to the home folder or anywhere, would carry a
// new chat out of the projects folder.
func orgLocalPrivateFolder(dir string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		info, err = os.Lstat(dir)
	}
	switch {
	case err != nil:
		return err
	case info.Mode()&os.ModeSymlink != 0:
		return errors.New("it is a link")
	case !info.IsDir():
		return errors.New("it is not a folder")
	}
	return nil
}

// orgLocalProjectPart is the last name of a project's default folder, as the
// desk names it, or "" when the project cannot be named.
func orgLocalProjectPart(engineHome, homeID, connection, signer, project string) string {
	if engineHome == "" || connection == "" || signer == "" || project == "" {
		return ""
	}
	scope := deskJSONArray(orgLocalHomeKey("project", engineHome, homeID), connection, signer)
	sum := sha256.Sum256([]byte(deskJSONArray(scope, project)))
	return ("Project-" + hex.EncodeToString(sum[:]))[:24]
}

// orgLocalChatPart is a chat's own folder name, for a turn that cannot name
// its project: one chat's, never shared with another.
func orgLocalChatPart(t appwire.OrgChatLocalTurn) string {
	sum := sha256.Sum256([]byte(deskJSONArray(strings.TrimSpace(t.Connection), strings.TrimSpace(t.ID), t.Chat)))
	return ("Chat-" + hex.EncodeToString(sum[:]))[:21]
}

// deskDefaultHome is the window's test for the default engine home, a folder
// named .codeaf (state/homeStorage.ts).
var deskDefaultHome = regexp.MustCompile(`(^|[\\/])\.codeaf[\\/]?$`)

// orgLocalHomeKey is the window's homeKeyOf(base): the name a record of this
// engine home is kept under, by its path and its folder's identity.
func orgLocalHomeKey(base, engineHome, id string) string {
	switch {
	case id != "":
		return base + "#" + deskFNV(engineHome+"\n"+id)
	case deskDefaultHome.MatchString(engineHome):
		return base
	}
	return base + "#" + deskFNV(engineHome)
}

// deskFNV is the window's FNV-1a over a string's UTF-16 code units, in base 36.
func deskFNV(s string) string {
	h := uint32(0x811c9dc5)
	for _, unit := range utf16.Encode([]rune(s)) {
		h = (h ^ uint32(unit)) * 0x01000193
	}
	return strconv.FormatUint(uint64(h), 36)
}

// deskJSONArray is a JSON array of strings written as the window's
// JSON.stringify and the desk's serde_json write one: no spaces, and only a
// quote, a backslash and a control character escaped, never the HTML
// characters or line separators Go's encoder escapes.
func deskJSONArray(items ...string) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('"')
		for _, r := range item {
			switch r {
			case '"':
				b.WriteString(`\"`)
			case '\\':
				b.WriteString(`\\`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				if r < 0x20 {
					fmt.Fprintf(&b, `\u%04x`, r)
				} else {
					b.WriteRune(r)
				}
			}
		}
		b.WriteByte('"')
	}
	b.WriteByte(']')
	return b.String()
}
