// Package regularfile is the one opener for a file somebody else chose the
// path of: a skill scan, a settings file, and the worker's read, edit and
// read_document hands. A pipe blocks in open itself, and a link to /dev/zero is
// read until memory runs out, so every such read goes through [Open] and a file
// that is not an ordinary one (or a link to one) is refused at once.
package regularfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// ErrNotRegular is what a refusal matches with errors.Is.
var ErrNotRegular = errors.New("not a regular file")

// ErrTooLarge refuses a whole-file read whose bytes exceed its bound.
var ErrTooLarge = errors.New("file exceeds read limit")

// NotRegularError names what the path turned out to be.
type NotRegularError struct{ Kind string }

func (e *NotRegularError) Error() string        { return "not a regular file (" + e.Kind + ")" }
func (e *NotRegularError) Is(target error) bool { return target == ErrNotRegular }

func notRegular(mode fs.FileMode) error { return &NotRegularError{Kind: kind(mode)} }

func kind(mode fs.FileMode) string {
	switch {
	case mode&fs.ModeNamedPipe != 0:
		return "a pipe"
	case mode&fs.ModeSocket != 0:
		return "a socket"
	case mode&fs.ModeCharDevice != 0:
		return "a device"
	case mode&fs.ModeDevice != 0:
		return "a device"
	case mode.IsDir():
		return "a directory"
	}
	return "not an ordinary file"
}

// Refusal words a [NotRegularError] the way the hands say it, or returns ""
// for any other error. shown is the path as the model wrote it.
func Refusal(shown string, err error) string {
	var nr *NotRegularError
	if errors.As(err, &nr) {
		return fmt.Sprintf("%s is not a regular file (%s), so it was not read", shown, nr.Kind)
	}
	return ""
}

// Open opens only ordinary files, including links to ordinary files. Stat
// rejects a pipe before open can block; Fstat checks the actual descriptor
// after open because another process can replace the path between those calls.
func Open(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, notRegular(info.Mode())
	}
	f, err := openNonblocking(path)
	if err != nil {
		return nil, err
	}
	info, err = f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return nil, notRegular(info.Mode())
	}
	return f, nil
}

// ReadHead reads at most limit bytes of an ordinary file.
func ReadHead(path string, limit int64) ([]byte, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// ReadWhole refuses a file larger than limit rather than returning a head that
// could be mistaken for the whole file. The extra byte catches a growing file.
func ReadWhole(path string, limit int64) ([]byte, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return nil, err
	} else if info.Size() > limit {
		return nil, ErrTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}
