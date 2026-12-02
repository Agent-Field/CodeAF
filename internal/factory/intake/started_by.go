package intake

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// stampStart keeps a start intake has just launched on the job
// ([factory.Item.StartedBy]). A job that cannot be written keeps the start it
// had: the launch stands either way.
func (in *Intake) stampStart(id int, by, how string, at time.Time) {
	_ = in.st.Update(id, func(cur *factory.Item) error {
		factory.StampStart(cur, by, how, at)
		return nil
	})
}
