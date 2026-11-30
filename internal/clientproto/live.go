package clientproto

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
)

const (
	LiveVersion      = 1
	MaxLiveRequest   = 4096
	MaxLiveReply     = MaxSlotBytes
	liveRequestLabel = "phone.live.request."
	liveReplyLabel   = "phone.live.reply."
	LiveClientIDSize = len("dev_") + 32
)

type LiveRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type LiveReply struct {
	Watch  bool            `json:"watch"`
	Type   bool            `json:"type"`
	Error  string          `json:"error,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
}

func ReadLiveFrame(r io.Reader, max int) ([]byte, error) {
	var size uint32
	if err := binary.Read(r, binary.BigEndian, &size); err != nil {
		return nil, err
	}
	if size == 0 || size > uint32(max) {
		return nil, errors.New("phone live frame exceeds limit")
	}
	body := make([]byte, size)
	_, err := io.ReadFull(r, body)
	return body, err
}

func WriteLiveFrame(w io.Writer, body []byte, max int) error {
	if len(body) == 0 || len(body) > max {
		return errors.New("phone live frame exceeds limit")
	}
	if err := binary.Write(w, binary.BigEndian, uint32(len(body))); err != nil {
		return err
	}
	n, err := w.Write(body)
	if err == nil && n != len(body) {
		return io.ErrShortWrite
	}
	return err
}

// The fresh server challenge binds both directions to one stream. The labels
// prevent a snapshot, a reply, or a recorded request from authorizing a read.
func liveSlot(label string, challenge [NonceSize]byte) string {
	return label + hex.EncodeToString(challenge[:])
}

func sealLive(label string, challenge [NonceSize]byte, client, executor string, payload any, peer, own *[32]byte) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	nonce, err := NewNonce()
	if err != nil {
		return nil, err
	}
	return SealSlot(SlotPlain{V: LiveVersion, Slot: liveSlot(label, challenge), Client: client, Executor: executor, Payload: raw}, nonce, peer, own)
}

func openLive(label string, challenge [NonceSize]byte, client, executor string, sealed []byte, peer, own *[32]byte, payload any) error {
	slot, err := OpenSlot(sealed, peer, own)
	if err != nil || slot.Slot != liveSlot(label, challenge) || slot.Client != client || slot.Executor != executor {
		return ErrSlot
	}
	return jsonUnmarshalStrict(slot.Payload, payload)
}

// ExchangeLive performs one authenticated read on an already dialed, reusable relay
// stream. The caller pins the executor key from a verified card and owns the
// stream deadline and close.
func ExchangeLive(stream io.ReadWriter, client, executor string, own, peer *[32]byte, request LiveRequest) (LiveReply, error) {
	var challenge [NonceSize]byte
	var reply LiveReply
	if _, err := io.ReadFull(stream, challenge[:]); err != nil {
		return reply, err
	}
	sealed, err := sealLive(liveRequestLabel, challenge, client, executor, request, peer, own)
	if err != nil {
		return reply, err
	}
	if len(client) != LiveClientIDSize {
		return reply, ErrSlot
	}
	if err := WriteLiveFrame(stream, append([]byte(client), sealed...), MaxLiveRequest); err != nil {
		return reply, err
	}
	body, err := ReadLiveFrame(stream, MaxLiveReply)
	if err != nil {
		return reply, err
	}
	err = openLive(liveReplyLabel, challenge, client, executor, body, peer, own, &reply)
	return reply, err
}

func OpenLiveRequest(challenge [NonceSize]byte, client, executor string, sealed []byte, peer, own *[32]byte) (LiveRequest, error) {
	var req LiveRequest
	err := openLive(liveRequestLabel, challenge, client, executor, sealed, peer, own, &req)
	return req, err
}

func SealLiveReply(challenge [NonceSize]byte, client, executor string, reply LiveReply, peer, own *[32]byte) ([]byte, error) {
	return sealLive(liveReplyLabel, challenge, client, executor, reply, peer, own)
}
