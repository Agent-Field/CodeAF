package appwire

// FeatureFollowsFollowedAt says follows.list rows carry followed_at, when the
// caller started following.
const FeatureFollowsFollowedAt = "follows.followed_at"

func init() { work2Features = append(work2Features, FeatureFollowsFollowedAt) }
