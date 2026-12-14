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

// StepGitEnvironment gives model commits the job's identity even when the
// runner has no Git configuration or the checkout names someone else.
func StepGitEnvironment(it factory.Item) []string {
	name, email := gitIdentity(factory.NormalizeHandle(it.Person()))
	return []string{
		"GIT_AUTHOR_NAME=" + name,
		"GIT_AUTHOR_EMAIL=" + email,
		"GIT_COMMITTER_NAME=" + name,
		"GIT_COMMITTER_EMAIL=" + email,
	}
}
