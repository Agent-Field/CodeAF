package factory

// ProjectTemplate is a reusable project shape scoped to one readable space.
type ProjectTemplate struct {
	Space    string               `json:"space"`
	ID       string               `json:"id"`
	Rev      int                  `json:"rev"`
	Name     string               `json:"name"`
	Headings []string             `json:"headings"`
	Rules    *WorkstreamRules     `json:"rules,omitempty"`
	Orders   []WorkstreamOrderNew `json:"orders"`
}
