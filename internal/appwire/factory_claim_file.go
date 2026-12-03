package appwire

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── factory.claim_file: a proof claim's file, from the factory that keeps it ─
//
// A claim's evidence may name the files it produced (evidence.files on
// factory.job's claims and steps): a screenshot, a log, a recording. The
// factory keeps their bytes with the job, and this reads one by its id. It is
// carried to GET /v1/jobs/{id}/files/{file}.
//
// IT IS THE JOB'S OWN READ: the factory answers only a caller who may see the
// job, and only for a file that job's claims name. Any other id, and a job the
// caller may not see, is not_found.

// FeatureFactoryClaimFiles is announced in hello when claims carry
// evidence.files and the engine serves factory.claim_file.
const FeatureFactoryClaimFiles = "factory.claim_files"

// FactoryClaimFileParams names one file of one job: File is its id
// (evidence.files[].id).
type FactoryClaimFileParams struct {
	Factory string `json:"factory"`
	Job     int    `json:"job"`
	File    string `json:"file"`
}

// FactoryClaimFile is one claim file with its bytes: Media is sniffed from
// them, and Data is base64 on the wire.
type FactoryClaimFile struct {
	Name  string `json:"name"`
	Media string `json:"media"`
	Size  int64  `json:"size"`
	Data  []byte `json:"data"`
}

// FactoryClaimFileReader is the engine's half of factory.claim_file.
type FactoryClaimFileReader interface {
	FactoryClaimFile(ctx context.Context, p FactoryClaimFileParams) (FactoryClaimFile, error)
}

func withFactoryClaimFileFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryClaimFileReader); ok {
		hello = withFeature(hello, FeatureFactoryClaimFiles)
	}
	return hello
}

func init() {
	methods["factory.claim_file"] = shaped[FactoryClaimFileParams, FactoryClaimFile](func(e Engine, raw json.RawMessage) (*FactoryClaimFile, error) {
		const name = "factory.claim_file"
		r, ok := e.(FactoryClaimFileReader)
		if _, isFactory := e.(Factory); !ok || !isFactory {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
		}
		var p FactoryClaimFileParams
		if err := decodeStrict(name, raw, &p); err != nil {
			return nil, err
		}
		if err := checkJobTarget(&p.Factory, p.Job); err != nil {
			return nil, err
		}
		if p.File = strings.TrimSpace(p.File); !factory.ValidClaimFileID(p.File) {
			return nil, Errorf(CodeBadParams, "file must be a claim file's id from evidence.files")
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := r.FactoryClaimFile(ctx, p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}
