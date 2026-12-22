package main

// ── AN ATTACHED FILE IN A CONVERSATION KEPT OFF THIS COMPUTER ───────────────
//
// An ordinary conversation is sent an attached file's path and reads it with
// its own tools ([appAttachWords]). A conversation the app keeps off this
// computer (appapptoolsonly.go) has no tool that reads a file, and its page
// promises that a file the person attaches reaches it as words in the message.
// Sent the path, it had a dead end and the person's folder layout besides.
//
// So it is sent the file's words, bounded as a paste is, and told when they
// were cut; the file is named by its own name and never by where it lives. A
// picture goes as the picture it already is, named the same way. Anything
// else, a file that is not text, a folder, a file that is gone, is a short
// note that it cannot be read here, so the model says so rather than looks.

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/skills"
)

// appOffComputerFileChars is the most characters of one attached file such a
// conversation is sent: one paste's bound ([appwire.MaxPasteChars]). The
// message's own bound ([appwire.MaxAttachChars]) holds across its files and
// pastes together.
const appOffComputerFileChars = appwire.MaxPasteChars

// appOffComputerWords is [appAttachWords] for a conversation kept off this
// computer: workspace is where a relative path is read from, and pictures the
// attachment ids that ride on the message as pictures.
func appOffComputerWords(workspace, text string, kept []appAttach, pictures map[string]bool) string {
	budget := appwire.MaxAttachChars
	for _, attach := range kept {
		budget -= attach.chars
	}
	var words strings.Builder
	words.WriteString(text)
	for _, attach := range kept {
		if words.Len() > 0 {
			words.WriteString("\n\n")
		}
		switch attach.view.Kind {
		case appwire.AttachFile:
			name := filepath.Base(filepath.Clean(attach.view.Path))
			if pictures[attach.view.ID] {
				words.WriteString("Attached picture: " + name + " (it is in this message as a picture)")
				continue
			}
			read := appReadAttachedText(appAttachFull(workspace, attach.view.Path), min(appOffComputerFileChars, budget))
			budget -= read.chars
			words.WriteString(read.words(name))
		case appwire.AttachLink:
			words.WriteString("Link: " + attach.view.URL)
		case appwire.AttachPaste:
			words.WriteString("Pasted text:\n```\n" + strings.TrimRight(attach.content, "\n") + "\n```")
		}
	}
	return words.String()
}

// appAttachedText is one attached file as such a conversation is sent it: its
// words and whether they were cut, or why there are none.
type appAttachedText struct {
	text  string
	chars int
	cut   bool
	// none is why no words are sent, "" when they are.
	none string
}

// The reasons an attached file sends no words.
const (
	appAttachedGone    = "it is no longer there"
	appAttachedFolder  = "a folder, which cannot be read here"
	appAttachedBinary  = "not text, so its words cannot be read here"
	appAttachedNoRoom  = "this message already carries as many words as it can, so this file's are left out"
	appAttachedRefused = "it could not be read"
)

// appReadAttachedText reads at most limit characters of the file at full. A
// file is text when its bytes hold no NUL and are UTF-8; a cut that falls
// inside a character takes that character out rather than send half of it.
func appReadAttachedText(full string, limit int) appAttachedText {
	info, err := os.Stat(full)
	switch {
	case err != nil:
		return appAttachedText{none: appAttachedGone}
	case info.IsDir():
		return appAttachedText{none: appAttachedFolder}
	case !info.Mode().IsRegular():
		return appAttachedText{none: appAttachedBinary}
	case limit <= 0:
		return appAttachedText{none: appAttachedNoRoom}
	}
	// A character is at most four bytes, so this many bytes hold limit
	// characters of any text; the opener refuses a FIFO or a device put in
	// the file's place since the stat.
	head, err := skills.ReadRegularHead(full, int64(limit)*utf8.UTFMax+utf8.UTFMax)
	if err != nil {
		return appAttachedText{none: appAttachedRefused}
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return appAttachedText{none: appAttachedBinary}
	}
	cut := int64(len(head)) < info.Size()
	if cut {
		for trimmed := 0; trimmed < utf8.UTFMax-1 && len(head) > 0 && !utf8.Valid(head); trimmed++ {
			head = head[:len(head)-1]
		}
	}
	if !utf8.Valid(head) {
		return appAttachedText{none: appAttachedBinary}
	}
	text, chars := string(head), utf8.RuneCount(head)
	if chars > limit {
		at, n := 0, 0
		for at = range text {
			if n == limit {
				break
			}
			n++
		}
		text, chars, cut = text[:at], limit, true
	}
	return appAttachedText{text: text, chars: chars, cut: cut}
}

// words is the file as the message carries it, named name.
func (t appAttachedText) words(name string) string {
	if t.none != "" {
		return "Attached file: " + name + " (" + t.none + ")"
	}
	if strings.TrimSpace(t.text) == "" && !t.cut {
		return "Attached file: " + name + " (it is empty)"
	}
	out := "Attached file " + name + ":\n```\n" + strings.TrimRight(t.text, "\n") + "\n```"
	if t.cut {
		out += "\n(" + name + " is longer: only its first " + strconv.Itoa(t.chars) + " characters are in this message.)"
	}
	return out
}

// appPictureIDs is the attachment ids a composed message carries as pictures.
func appPictureIDs(composed *appComposed) map[string]bool {
	if composed == nil || len(composed.media) == 0 {
		return nil
	}
	ids := make(map[string]bool, len(composed.media))
	for _, media := range composed.media {
		ids[media.ID] = true
	}
	return ids
}
