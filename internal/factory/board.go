package factory

// LeaseFile is the claims document beside the numbered job files. Its live
// holds and expiries are separate inputs from the board file version.
const LeaseFile = "leases.json"

// Board is one immutable reading of the job files. All slices, maps and items
// are shared: readers must copy any field they change. Version belongs to the
// store instance, and is not a durable revision or an authorization decision.
type Board struct {
	Version       uint64
	Items         []Item
	Issues        []Item
	ByID          map[int]Item
	ByPolicyGroup map[string][]Item
}
