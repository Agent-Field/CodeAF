package run

import "github.com/Agent-Field/codeaf/internal/factory"

func gitIdentity(handle string) (name, email string) {
	if handle == "" {
		handle = "codeaf"
	}
	return handle, handle + "@users.noreply.github.com"
}

func gitIdentityArgs(handle string, args ...string) []string {
	name, email := gitIdentity(handle)
	return append([]string{"-c", "user.name=" + name, "-c", "user.email=" + email}, args...)
}

// GitIdentity is who the job's commits are by: the job's person, and
// codeaf when the job has no person. A step handed the job's doors is
// handed this too, so its node commits as the job's person rather than as
// whatever Git configuration its image carries.
func GitIdentity(it factory.Item) (name, email string) {
	return gitIdentity(factory.NormalizeHandle(it.Person()))
}

// StepGitEnvironment gives model commits the job's identity even when the
// runner has no Git configuration or the checkout names someone else.
func StepGitEnvironment(it factory.Item) []string {
	name, email := GitIdentity(it)
	return []string{
		"GIT_AUTHOR_NAME=" + name,
		"GIT_AUTHOR_EMAIL=" + email,
		"GIT_COMMITTER_NAME=" + name,
		"GIT_COMMITTER_EMAIL=" + email,
	}
}
