package syncsetup

import (
	"context"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/filesdoor"
	"github.com/Agent-Field/codeaf/internal/pair"
)

// RemoteChatStart is installed by the desktop engine. The supplied permit
// check reads the holder's current policy for the authenticated device.
var RemoteChatStart func(ctx context.Context, home, device, local string, permitsType func() bool, raw []byte) []byte

func (s *Sync) chatStartRequest(ctx context.Context, device string, raw []byte) []byte {
	permit := func() bool { return s.GrantsRemoteType(device) }
	// Use a fresh roster for a request that can create a chat. The transport
	// also authenticates the device and checks the usual roster on every call.
	if len(raw) != 0 {
		check, cancel := context.WithTimeout(ctx, DeviceRequestWithin)
		active, err := s.activeDevices(check)
		cancel()
		if err != nil || !active[device] {
			return nil
		}
	}
	return RemoteChatStart(ctx, s.Home, device, s.Device.ID(), permit, raw)
}

// GrantsRemoteType reads the Type switch this computer grants to the named
// device. Callers independently authenticate the device against the roster.
func (s *Sync) GrantsRemoteType(device string) bool {
	p, _ := pair.Permits().For(s.Identity.ID(), device)
	return config.RemoteControlOn() && p.Drive
}

func (s *Sync) AskRemoteChatStart(ctx context.Context, target string, raw []byte) ([]byte, error) {
	return filesdoor.ChatStart(ctx, filesdoor.SourceConfig{
		Service: s.Relay, Identity: s.Identity, Device: s.Device, TargetID: target,
	}, raw)
}
