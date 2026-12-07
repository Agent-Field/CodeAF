package afibrain

// Importance ranks how much a Topic matters, 0 to 3.
type Importance int

const (
	ImportanceLow      Importance = 0
	ImportanceNormal   Importance = 1
	ImportanceHigh     Importance = 2
	ImportanceCritical Importance = 3
)

// Clamp keeps an importance a model proposed inside 0..3.
func (i Importance) Clamp() Importance {
	switch {
	case i < ImportanceLow:
		return ImportanceLow
	case i > ImportanceCritical:
		return ImportanceCritical
	}
	return i
}
