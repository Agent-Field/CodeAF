package main

import (
	"context"
	"os"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientrun"
	"github.com/Agent-Field/codeaf/internal/session"
)

func (b *appBackend) ReadPhoneArtifact(agent, id, version string, offset int64) (clientrun.PhoneArtifactChunk, error) {
	const maxPhoneAsset = 32 << 20
	var out clientrun.PhoneArtifactChunk
	row, err := b.deliverRow(agent, id)
	if err != nil {
		return out, err
	}
	known := b.deliverEnv().agent(agent)
	ctx, cancel := context.WithTimeout(context.Background(), appDeliverReadTime)
	defer cancel()
	live := session.ResolveDeliverableSource(ctx, row, known.roots, known.workspace).Live
	if live.State == session.MediaChanged || live.Version != "" && version != live.Version {
		return out, appwire.Errorf(appwire.CodeConflict, "the recorded file changed")
	}
	if live.State != session.MediaAvailable || live.Path == "" || !live.HasBytes {
		return out, appwire.Errorf(appwire.CodeNotFound, "the file is unavailable")
	}
	if live.Bytes > maxPhoneAsset {
		return out, appwire.Errorf(appwire.CodeTooLarge, "the file is too large to download to a phone")
	}
	if offset < 0 || offset > live.Bytes {
		return out, appwire.Errorf(appwire.CodeBadParams, "the offset is outside the file")
	}
	file, err := openAppRestFile(live.Path)
	if err != nil {
		return out, appwire.Errorf(appwire.CodeNotFound, "the file is unavailable")
	}
	defer file.Close()
	pinned := func() bool {
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
		named, err := os.Lstat(live.Path)
		if err != nil || !os.SameFile(named, info) {
			return false
		}
		ctime, dev, ino := session.FileIdentity(info)
		return session.FileVersion(info.Size(), info.ModTime().UnixNano(), ctime, dev, ino) == version
	}
	if !pinned() {
		return out, appwire.Errorf(appwire.CodeConflict, "the recorded file changed")
	}
	bytes := make([]byte, min(clientrun.PhoneArtifactChunkBytes, live.Bytes-offset))
	if len(bytes) > 0 {
		if _, err := file.ReadAt(bytes, offset); err != nil {
			return out, appwire.Errorf(appwire.CodeConflict, "the recorded file changed while being read")
		}
	}
	if !pinned() {
		return out, appwire.Errorf(appwire.CodeConflict, "the recorded file changed while being read")
	}
	out.Bytes, out.Version, out.Total = bytes, version, live.Bytes
	if end := offset + int64(len(bytes)); end < live.Bytes {
		out.Next = end
	}
	return out, nil
}
