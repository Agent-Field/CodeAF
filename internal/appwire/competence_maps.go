package appwire

// FeatureCompetenceMaps is the hello word and the method: competence.maps
// {scope?} answers every model's competence.map for one scope in one read, so
// the Good-at grid's scope filter (All scopes, one place) needs no N reads.
const FeatureCompetenceMaps = "competence.maps"

// CompetenceMapsMost is how many models one competence.maps answers; the rest
// are counted in Omitted.
const CompetenceMapsMost = 24

type CompetenceMapsParams struct {
	Scope string `json:"scope,omitempty"`
}

// CompetenceMaps is one map per model with results, newest first, all read
// under the same scope.
type CompetenceMaps struct {
	Scope   string          `json:"scope"`
	Maps    []CompetenceMap `json:"maps"`
	Omitted int             `json:"omitted"`
}

type competenceMaps interface {
	CompetenceMaps(CompetenceMapsParams) (CompetenceMaps, error)
}

func withCompetenceMapsFeature(h Hello, e Engine) Hello {
	if _, ok := e.(competenceMaps); ok {
		h = withFeature(h, FeatureCompetenceMaps)
	}
	return h
}

func init() {
	methods[FeatureCompetenceMaps] = typed(func(e Engine, p CompetenceMapsParams) (*CompetenceMaps, error) {
		c, ok := e.(competenceMaps)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", FeatureCompetenceMaps)
		}
		r, err := c.CompetenceMaps(p)
		if r.Maps == nil {
			r.Maps = []CompetenceMap{}
		}
		return &r, err
	})
}
