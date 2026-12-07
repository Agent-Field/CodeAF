package pair

import (
	"errors"
	"strings"
)

var errMissingChatShare = errors.New("a chat share needs a device and a chat")

// ChatFor is what device may do in chat by a share of that chat alone. A
// missing, unreadable or foreign file shares nothing.
func (b *PermitBook) ChatFor(identity, device, chat string) Permit {
	b.mu.Lock()
	defer b.mu.Unlock()
	var f permitFile
	if ok, err := b.read(&f); err != nil || !ok || identity == "" || f.Identity != identity {
		return Permit{}
	}
	row, ok := f.Chats[device][chat]
	if !ok {
		return Permit{}
	}
	return Permit{Watch: row.Watch || row.Drive, Drive: row.Drive}
}

// ChatShared says device holds a share of at least one chat.
func (b *PermitBook) ChatShared(identity, device string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	var f permitFile
	if ok, err := b.read(&f); err != nil || !ok || identity == "" || f.Identity != identity {
		return false
	}
	return len(f.Chats[device]) > 0
}

// ChatTypes says device holds a share that lets it type in some chat.
func (b *PermitBook) ChatTypes(identity, device string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	var f permitFile
	if ok, err := b.read(&f); err != nil || !ok || identity == "" || f.Identity != identity {
		return false
	}
	for _, row := range f.Chats[device] {
		if row.Drive {
			return true
		}
	}
	return false
}

// ChatShares is every device chat is shared to, and what each may do.
func (b *PermitBook) ChatShares(identity, chat string) map[string]Permit {
	b.mu.Lock()
	defer b.mu.Unlock()
	var f permitFile
	if ok, err := b.read(&f); err != nil || !ok || identity == "" || f.Identity != identity {
		return nil
	}
	out := map[string]Permit{}
	for device, chats := range f.Chats {
		if row, ok := chats[chat]; ok {
			out[device] = Permit{Watch: row.Watch || row.Drive, Drive: row.Drive}
		}
	}
	return out
}

// SetChat shares chat to device, changing only the switches named. Typing
// implies watching. A share with both switches off is removed.
func (b *PermitBook) SetChat(identity, device, chat string, watch, drive *bool) error {
	device, chat = strings.TrimSpace(device), strings.TrimSpace(chat)
	if identity == "" || device == "" || chat == "" {
		return errMissingChatShare
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var f permitFile
	_, _ = b.read(&f)
	if f.Identity != identity {
		f = freshPermitFile(identity)
	}
	cur := f.Chats[device][chat]
	if watch != nil {
		cur.Watch = *watch
		if !*watch {
			cur.Drive = false
		}
	}
	if drive != nil {
		cur.Drive = *drive
		if *drive {
			cur.Watch = true
		}
	}
	if f.Chats == nil {
		f.Chats = map[string]map[string]permitDefaults{}
	}
	if !cur.Watch && !cur.Drive {
		delete(f.Chats[device], chat)
		if len(f.Chats[device]) == 0 {
			delete(f.Chats, device)
		}
	} else {
		if f.Chats[device] == nil {
			f.Chats[device] = map[string]permitDefaults{}
		}
		f.Chats[device][chat] = cur
	}
	return b.write(f)
}
