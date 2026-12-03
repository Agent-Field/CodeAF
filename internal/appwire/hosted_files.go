package appwire

type HostedFileAsk struct {
	ID        string `json:"id"`
	Action    string `json:"action"`
	Path      string `json:"path,omitempty"`
	LocalPath string `json:"local_path,omitempty"`
}

type HostedFileEntry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
}

type HostedFileResult struct {
	Entries   []HostedFileEntry `json:"entries"`
	Image     []byte            `json:"image,omitempty"`
	ImageType string            `json:"image_type,omitempty"`
	Truncated bool              `json:"truncated,omitempty"`
}

type HostedFileEngine interface {
	HostedFiles(HostedFileAsk) (HostedFileResult, error)
}

func init() {
	methods["agents.hosted_files"] = typed(func(e Engine, p HostedFileAsk) (*HostedFileResult, error) {
		hosted, ok := e.(HostedFileEngine)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve hosted session files")
		}
		if _, _, ok := ParseHostedAgentID(p.ID); !ok {
			return nil, Errorf(CodeBadParams, "Choose a hosted session.")
		}
		out, err := hosted.HostedFiles(p)
		out.Entries = nonNil(out.Entries)
		return &out, err
	})
}
