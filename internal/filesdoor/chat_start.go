package filesdoor

import (
	"context"
	"errors"
)

// ChatStart exchanges one request with the paired host. An ambiguous reply is
// left to the caller, so a write is never retried by the transport.
func ChatStart(ctx context.Context, cfg SourceConfig, request []byte) ([]byte, error) {
	if len(request)+1 > MaxRequestBytes {
		return nil, errors.New("chat start request is too large")
	}
	s := NewSource(cfg)
	defer s.Close()
	tunnel, err := s.handshake(ctx)
	if err != nil {
		return nil, err
	}
	defer tunnel.Close()
	defer context.AfterFunc(ctx, func() { _ = tunnel.Close() })()
	if _, err := writeMessage(tunnel, typeChatStart, request); err != nil {
		return nil, err
	}
	typ, body, _, err := readMessage(tunnel, MaxRequestBytes)
	if err != nil {
		return nil, err
	}
	if typ != typeChatStart|answerBit {
		return nil, protocolf("unexpected chat start reply")
	}
	return body, nil
}
