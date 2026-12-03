package appwire

// FeatureDevicesChatShare says devices.chat_share and devices.chat_shares
// exist: a chat on this computer shared to one paired computer by name. The
// share admits that computer to that chat alone, on the relay, whatever its
// computer-wide permit says, and counts for nothing while remote control is
// off. Absent unless remote control is on.
const FeatureDevicesChatShare = "devices.chat_share"

// DeviceChatShareParams is devices.chat_share. Only the switches named
// change; typing implies watching, and a share with both off is removed.
type DeviceChatShareParams struct {
	Chat   string `json:"chat"`
	Device string `json:"device"`
	Watch  *bool  `json:"watch,omitempty"`
	Drive  *bool  `json:"drive,omitempty"`
}

// DeviceChatSharesParams is devices.chat_shares.
type DeviceChatSharesParams struct {
	Chat string `json:"chat"`
}

// DeviceChatShare is one computer a chat is shared to.
type DeviceChatShare struct {
	Device string `json:"device"`
	Name   string `json:"name,omitempty"`
	Watch  bool   `json:"watch"`
	Drive  bool   `json:"drive"`
}

// DeviceChatSharesResult is every computer the chat is shared to, as it
// stands after the change.
type DeviceChatSharesResult struct {
	Chat   string            `json:"chat"`
	Shares []DeviceChatShare `json:"shares"`
	Line   string            `json:"line,omitempty"`
}

func (p *DeviceChatShareParams) UnmarshalJSON(raw []byte) error {
	type plain DeviceChatShareParams
	return decodeStrict("devices.chat_share", raw, (*plain)(p))
}

func (p *DeviceChatSharesParams) UnmarshalJSON(raw []byte) error {
	type plain DeviceChatSharesParams
	return decodeStrict("devices.chat_shares", raw, (*plain)(p))
}

// DeviceChatSharer shares one chat on this computer to a paired computer.
type DeviceChatSharer interface {
	ShareChatToDevice(DeviceChatShareParams) (DeviceChatSharesResult, error)
	ChatDeviceShares(chat string) (DeviceChatSharesResult, error)
}

func chatSharer(e Engine) (DeviceChatSharer, error) {
	door, ok := e.(DeviceChatSharer)
	if offer, asked := e.(DevicePermitOffer); !ok || !asked || !offer.DevicePermitsOffered() {
		return nil, Errorf(CodeUnknownMethod, "this engine does not share chats to other computers")
	}
	return door, nil
}

func withDevicesChatShareFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(DeviceChatSharer); ok {
		if offer, asked := e.(DevicePermitOffer); asked && offer.DevicePermitsOffered() {
			hello = withFeature(hello, FeatureDevicesChatShare)
		}
	}
	return hello
}

func init() {
	methods["devices.chat_share"] = typed(func(e Engine, p DeviceChatShareParams) (*DeviceChatSharesResult, error) {
		door, err := chatSharer(e)
		if err != nil {
			return nil, err
		}
		if _, err := required("chat", p.Chat); err != nil {
			return nil, err
		}
		if _, err := required("device", p.Device); err != nil {
			return nil, err
		}
		if p.Watch == nil && p.Drive == nil {
			return nil, Errorf(CodeBadParams, "name the switch to change: watch, drive or both")
		}
		got, err := door.ShareChatToDevice(p)
		got.Shares = nonNil(got.Shares)
		return &got, err
	})
	methods["devices.chat_shares"] = typed(func(e Engine, p DeviceChatSharesParams) (*DeviceChatSharesResult, error) {
		door, err := chatSharer(e)
		if err != nil {
			return nil, err
		}
		if _, err := required("chat", p.Chat); err != nil {
			return nil, err
		}
		got, err := door.ChatDeviceShares(p.Chat)
		got.Shares = nonNil(got.Shares)
		return &got, err
	})
}
