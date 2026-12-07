package serve

import "github.com/Agent-Field/codeaf/internal/factory"

// stampStart keeps a start the factory has just launched on the job
// ([factory.Item.StartedBy]). A job that cannot be written keeps the start it
// had: the launch stands either way.
func (h *Handler) stampStart(id int, by, how string) {
	st := h.config.Store
	if st == nil {
		return
	}
	_ = st.Update(id, func(cur *factory.Item) error {
		factory.StampStart(cur, by, how, h.clock())
		return nil
	})
}
