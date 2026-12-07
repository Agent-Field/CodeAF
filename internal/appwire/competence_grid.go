package appwire

// FeatureCompetenceGrid says competence.grid answers several models' maps in
// one call.
const FeatureCompetenceGrid = "competence.grid"

// CompetenceGridMost bounds one grid read; the good-at page shows eight.
const CompetenceGridMost = 8

// CompetenceGridParams is competence.grid's params: one to eight exact model
// ids, each read as competence.map reads it, under one scope.
type CompetenceGridParams struct {
	Models []string `json:"models"`
	Scope  string   `json:"scope,omitempty"`
}

// CompetenceGrid is each asked model's map, in the order asked.
type CompetenceGrid struct {
	Maps []CompetenceMap `json:"maps"`
}

func withCompetenceGridFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Competencer); ok {
		hello = withFeature(hello, FeatureCompetenceGrid)
	}
	return hello
}

func init() {
	methods[FeatureCompetenceGrid] = typed(func(e Engine, p CompetenceGridParams) (*CompetenceGrid, error) {
		c, err := competencer(e, FeatureCompetenceGrid)
		if err != nil {
			return nil, err
		}
		if len(p.Models) == 0 || len(p.Models) > CompetenceGridMost {
			return nil, Errorf(CodeBadParams, "competence.grid takes one to %d models", CompetenceGridMost)
		}
		out := CompetenceGrid{Maps: make([]CompetenceMap, 0, len(p.Models))}
		seen := map[string]bool{}
		for _, model := range p.Models {
			if _, err := required("models[]", model); err != nil {
				return nil, err
			}
			if seen[model] {
				return nil, Errorf(CodeBadParams, "competence.grid names %s twice", model)
			}
			seen[model] = true
			m, err := c.CompetenceMap(CompetenceMapParams{Model: model, Scope: p.Scope})
			if err != nil {
				return nil, err
			}
			out.Maps = append(out.Maps, m)
		}
		return &out, nil
	})
}
