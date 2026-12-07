package store

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// claimFilesDir is where a job keeps the bytes of the files its claims name
// ([factory.ClaimFile]), under the store's root: <dir>/<job>/<id>. The id is
// the bytes' own sha256, so a file kept twice is one file and no id can reach
// outside its job's folder.
const claimFilesDir = "claim-files"

func (st *Store) claimFilePath(job int, id string) string {
	return filepath.Join(st.root, claimFilesDir, strconv.Itoa(job), id)
}

// errClaimFileID is an id that is not a kept file's.
var errClaimFileID = errors.New("factory store: a claim file's id is the sha256 of its bytes, in hex")

// PutClaimFile keeps data as job's claim file id. Bytes whose sha256 is not
// id are refused, so a file is always what its id says.
func (st *Store) PutClaimFile(job int, id string, data []byte) error {
	if err := checkID(job); err != nil {
		return err
	}
	if !factory.ValidClaimFileID(id) || factory.DescribeClaimFile("", data).ID != id {
		return errClaimFileID
	}
	if len(data) > factory.ClaimFileMost {
		return errors.New("factory store: a claim file is at most " + factory.ClaimFileMostWords)
	}
	path := st.claimFilePath(job, id)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeAtomic(path, data)
}

// ClaimFileData is the bytes of job's claim file id, or found false when the
// job keeps none by that id.
func (st *Store) ClaimFileData(job int, id string) (data []byte, found bool, err error) {
	if err := checkID(job); err != nil {
		return nil, false, err
	}
	if !factory.ValidClaimFileID(id) {
		return nil, false, errClaimFileID
	}
	data, err = os.ReadFile(st.claimFilePath(job, id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// HasClaimFile says job keeps claim file id.
func (st *Store) HasClaimFile(job int, id string) bool {
	if checkID(job) != nil || !factory.ValidClaimFileID(id) {
		return false
	}
	info, err := os.Stat(st.claimFilePath(job, id))
	return err == nil && info.Mode().IsRegular()
}

// DeleteClaimFiles deletes every claim file job keeps. A dropped job keeps
// none of its files.
func (st *Store) DeleteClaimFiles(job int) error {
	if err := checkID(job); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(st.root, claimFilesDir, strconv.Itoa(job)))
}
