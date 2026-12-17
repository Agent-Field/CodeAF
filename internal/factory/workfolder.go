package factory

import (
	"fmt"
	"strings"
)

// WorkFolderName is the name of the folder a job's worktree lives in under
// the runner's work root: `<repo-short>-<digits>`. The short name is the text
// after the last "/" of the repository, `item` when there is none; the digits
// are the item's number as a folder and a branch spell it, the digits of its
// ref ([Item.KeyRef]) or, for an item with no number (a CI run), its ref and
// its id, so two of those never share a folder. The runner makes the folder
// by it (run.Workdirs.Dir), and a published pull request names its paths from
// it ([repoRelative]), so the two never disagree.
func WorkFolderName(it Item) string {
	repo := strings.TrimSpace(it.Repo)
	repo = repo[strings.LastIndex(repo, "/")+1:]
	if repo == "" {
		repo = "item"
	}
	if d, ok := strings.CutPrefix(it.KeyRef(), "#"); ok {
		return repo + "-" + d
	}
	return fmt.Sprintf("%s-%s-%d", repo, it.KeyRef(), it.ID)
}
