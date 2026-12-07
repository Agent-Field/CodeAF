package factory

// QKindGitHubAccess is a member's job the organization's server runner could
// not take because its starter has no GitHub access on the organization
// server: the job runs as its starter, and git goes through the server with
// their own access, never a shared one. It waits in Needs you asking the
// starter, as a question only they answer: yes once they have added their
// GitHub access (it goes back to the queue), no to stop.
const QKindGitHubAccess = "github_access"

// GitHubAccessAsk is the question such a job asks its starter.
const GitHubAccessAsk = "This job runs as you on the organization's server, and you have no GitHub access there yet. Sign in with GitHub or add your GitHub access in Settings, then carry on, or stop?"

// GitHubAccessStill is the refusal of a carry-on while there is still none.
const GitHubAccessStill = "You still have no GitHub access on the organization's server. Sign in with GitHub or add it in Settings first."

// AskGitHubAccess puts a queued job in Needs you on its starter's missing
// GitHub access. It answers false, changing nothing, for a job that is not
// queued or already asks.
func AskGitHubAccess(it *Item) bool {
	if it.State != StateQueued || it.QKind == QKindGitHubAccess {
		return false
	}
	it.State, it.Question, it.QKind = StateNeedsYou, GitHubAccessAsk, QKindGitHubAccess
	return true
}

// GitHubAccessGiven sends a job that waited on its starter's GitHub access
// back to the queue. It answers false for any other job.
func GitHubAccessGiven(it *Item) bool {
	if it.State != StateNeedsYou || it.QKind != QKindGitHubAccess {
		return false
	}
	it.State, it.Question, it.QKind = StateQueued, "", ""
	return true
}

// NeedsGitHubAccess is a read of Repo for a member on the organization's
// server that found the member has no GitHub access there. A member's job
// reads GitHub only as that member, never through a connection the server
// holds, so the read is refused in words the member can act on.
type NeedsGitHubAccess struct{ Repo string }

func (e NeedsGitHubAccess) Error() string {
	return "Add your GitHub access to start jobs on " + e.Repo + "."
}
