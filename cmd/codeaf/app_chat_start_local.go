package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/guard"
)

type appChatStartLocalRequest struct {
	Device string               `json:"device"`
	Params appChatStartTransfer `json:"params"`
}

const appChatStartLocalMax = 64 << 10

// A terminal or engine daemon can own the files door before the desktop starts.
// The one desktop engine holding app.lock accepts its authenticated requests
// over a same-user socket and checks the destination's permit again.
func (b *appBackend) serveChatStarts() func() {
	path, err := appChatStartSocket(b.relayHome())
	if err == nil {
		// runApp holds app.lock, so no other serving app owns a stale path.
		_ = os.Remove(path)
		var listener net.Listener
		listener, err = net.Listen("unix", path)
		if err == nil {
			if err = os.Chmod(path, 0600); err == nil {
				ctx, cancel := context.WithCancel(context.Background())
				guard.Go("app/chat start receiver", func() {
					for {
						conn, err := listener.Accept()
						if err != nil {
							return
						}
						guard.Go("app/chat start request", func() { b.receiveLocalChatStart(ctx, conn) })
					}
				})
				return func() { cancel(); _ = listener.Close() }
			}
			_ = listener.Close()
		}
	}
	log.Printf("chat start receiver: %v", err)
	return func() {}
}

func (b *appBackend) receiveLocalChatStart(parent context.Context, conn net.Conn) {
	defer conn.Close()
	ctx, cancel := context.WithTimeout(parent, appChatStartWithin)
	defer cancel()
	_ = conn.SetDeadline(time.Now().Add(appChatStartWithin))
	var ask appChatStartLocalRequest
	d := json.NewDecoder(io.LimitReader(conn, appChatStartLocalMax))
	d.DisallowUnknownFields()
	if err := d.Decode(&ask); err != nil {
		return
	}
	s, err := syncOf()
	if err != nil || ask.Params.Destination != s.Device.ID() {
		return
	}
	roster, err := s.Dir.List(ctx)
	if err != nil {
		return
	}
	if row, ok := roster.Devices[ask.Device]; !ok || row.Revoked || ask.Device == s.Device.ID() {
		return
	}
	got, err := b.acceptChatStart(ctx, ask.Device, appwire.ChatStartParams(ask.Params.ChatStartPayload), func() bool { return s.GrantsRemoteType(ask.Device) }, ask.Params.Files...)
	_ = json.NewEncoder(conn).Encode(appChatStartAnswer(got, err))
}

func forwardLocalChatStart(ctx context.Context, home, device string, p appChatStartTransfer) (appChatStartReply, error) {
	path, err := appChatStartSocket(home)
	if err != nil {
		return appChatStartReply{}, err
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		return appChatStartReply{}, appwire.Errorf(appwire.CodeUnreachable, "open the desktop on the destination computer")
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	if err := json.NewEncoder(conn).Encode(appChatStartLocalRequest{Device: device, Params: p}); err != nil {
		return appChatStartReply{}, err
	}
	var reply appChatStartReply
	err = json.NewDecoder(io.LimitReader(conn, appChatStartLocalMax)).Decode(&reply)
	return reply, err
}

func appChatStartSocket(home string) (string, error) {
	path, err := factoryRunnerSocket(home)
	return strings.TrimSuffix(path, ".sock") + ".chat", err
}
