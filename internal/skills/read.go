package skills

import (
	"io/fs"
	"path/filepath"
	"sort"
)

// MaxListedFiles bounds how many supporting file names Contents lists.
const MaxListedFiles = 200

// Contents is one skill's own SKILL.md and the names of the regular files
// beside it, relative to the skill folder. Symbolic links are neither
// followed nor listed, so a skill's listing never reaches outside its folder.
// More says the listing stopped at MaxListedFiles.
type Contents struct {
	SkillMD string
	Files   []string
	// Sizes is each listed file's size in bytes, by its name in Files.
	Sizes map[string]int64
	More  bool
}

// Read is the contents of the skill that lives in dir.
func Read(dir string) (Contents, error) {
	body, err := readSkillFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return Contents{}, err
	}
	out := Contents{SkillMD: string(body), Files: []string{}, Sizes: map[string]int64{}}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, rerr := filepath.Rel(dir, path)
		if rerr != nil || rel == "SKILL.md" {
			return nil
		}
		if len(out.Files) == MaxListedFiles {
			out.More = true
			return fs.SkipAll
		}
		out.Files = append(out.Files, filepath.ToSlash(rel))
		if info, ierr := d.Info(); ierr == nil {
			out.Sizes[filepath.ToSlash(rel)] = info.Size()
		}
		return nil
	})
	sort.Strings(out.Files)
	return out, err
}
