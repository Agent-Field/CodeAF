package main

import (
	"bytes"
	"context"
	"strings"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

func (b *appBackend) CheckoutRead(q appwire.CheckoutReadQuery) (out appwire.CheckoutReadResult, err error) {
	err = b.withCheckoutSlot(q.Agent, "checkout.read", func(ctx context.Context, workspace string) (err error) {
		out, err = appCheckoutRead(ctx, workspace, q)
		return err
	})
	return out, err
}

func appCheckoutRead(ctx context.Context, workspace string, q appwire.CheckoutReadQuery) (appwire.CheckoutReadResult, error) {
	var out appwire.CheckoutReadResult
	row, err := appCheckoutRowFor(ctx, workspace, q.CheckoutPathQuery)
	if err != nil {
		return out, err
	}
	snap, entry := row.snap, row.entry
	stale := func() error {
		return &appwire.Error{Code: appwire.CodeConflict, Message: "the displayed checkout revision is no longer current",
			Detail: appwire.ConflictDetail{Reason: appwire.ConflictStaleRevision}}
	}
	if q.Repo != snap.top || q.Revision != snap.out.Revision {
		return out, stale()
	}
	if entry.Submodule || entry.Index == "deleted" || entry.Worktree == "deleted" ||
		(entry.Kind != appwire.CheckoutChanged && entry.Kind != appwire.CheckoutRenamed && entry.Kind != appwire.CheckoutUntracked) {
		return out, appwire.Errorf(appwire.CodeNotFound, "that checkout row has no readable working file")
	}
	paths := []string{entry.Path}
	if entry.OldPath != "" {
		paths = append(paths, entry.OldPath)
	}
	if len(snap.named) > 0 {
		attrs, failure := snap.g.out(snap.top, 4<<10, append([]string{"check-attr", "-z", "filter", "--"}, paths...)...)
		if failure != nil {
			return out, appwire.Errorf(appwire.CodeConflict, "the checkout's file filter prevents a whole-file read")
		}
		parts := strings.Split(attrs, "\x00")
		for i := 2; i < len(parts); i += 3 {
			if snap.named["filter."+parts[i]] {
				return out, appwire.Errorf(appwire.CodeConflict, "the checkout's file filter prevents a whole-file read")
			}
		}
	}
	stamps := appRowStamps(row, paths)
	data, reason := appReadContained(snap.top, entry.Path, int64(min(appwire.FileReadMax, snap.g.left)))
	snap.g.left -= len(data)
	switch reason {
	case "too_large":
		return out, appwire.Errorf(appwire.CodeTooLarge, "the whole file exceeds the checkout read limit")
	case "":
	default:
		return out, appwire.Errorf(appwire.CodeNotFound, "the checkout file could not be read safely")
	}
	again, overflow, failure := snap.read()
	if failure != nil || overflow {
		return out, appwire.Errorf(appwire.CodeBusy, "the checkout revision could not be confirmed")
	}
	if again != snap.text || appRowStamps(row, paths) != stamps {
		return out, stale()
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return out, appwire.Errorf(appwire.CodeBadParams, "the checkout file is not UTF-8 text")
	}
	return appwire.CheckoutReadResult{Repo: snap.top, Revision: q.Revision, Path: entry.Path, Text: string(data)}, nil
}
