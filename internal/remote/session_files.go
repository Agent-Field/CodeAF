package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/session"
)

const (
	MethodSessionFiles    = "Session.Files"
	MethodSessionFileRead = "Session.FileRead"
	MethodSessionFileAdd  = "Session.FileAdd"
	SessionFileMax        = maxFetchBytes
	// SessionMessageFrameMax leaves room for base64 and the message envelope.
	SessionMessageFrameMax = 24 << 20
)

func (c *Client) SessionFiles(path string) (DirListing, error) {
	return sessionFileCall[DirListing](c, nil, MethodSessionFiles, ListDirArgs{Path: path})
}

func (c *Client) SessionFileRead(path string) (FetchedFile, error) {
	return sessionFileCall[FetchedFile](c, nil, MethodSessionFileRead, FetchFileArgs{Path: path})
}

func (c *Client) SessionFileAdd(name string, data []byte) (DepositedFile, error) {
	return sessionFileCall[DepositedFile](c, nil, MethodSessionFileAdd, WireFile{Name: name, Bytes: data})
}

func sessionFileCall[T any](c *Client, ctx context.Context, method string, args any) (T, error) {
	var out T
	payload, err := c.call(ctx, method, args)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(payload, &out)
	return out, err
}

// A hosted session's shared files live under its workspace. Its engine home,
// credentials and conversation state are outside this root.
func (s *server) sessionFiles(call Frame) (json.RawMessage, error) {
	workspace, _ := s.session.folder()
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, errors.New("could not open the session workspace")
	}
	defer root.Close()
	switch call.Method {
	case MethodSessionFiles:
		args, err := arg[ListDirArgs](call)
		if err != nil {
			return nil, err
		}
		return listSessionFiles(root, args.Path)
	case MethodSessionFileRead:
		args, err := arg[FetchFileArgs](call)
		if err != nil {
			return nil, err
		}
		return readSessionFile(root, args.Path)
	case MethodSessionFileAdd:
		file, err := arg[WireFile](call)
		if err != nil {
			return nil, err
		}
		return addSessionFile(root, file)
	default:
		return nil, errors.New("unknown session file action")
	}
}

func listSessionFiles(root *os.Root, path string) (json.RawMessage, error) {
	if !filepath.IsLocal(path) {
		return nil, errors.New("choose a folder in this session")
	}
	rows, err := fs.ReadDir(root.FS(), path)
	if err != nil {
		return nil, errors.New("could not read this session folder")
	}
	result := DirListing{Path: path, Entries: []DirEntry{}}
	for _, row := range rows {
		if !row.IsDir() && !row.Type().IsRegular() {
			continue
		}
		if len(result.Entries) == listDirMax {
			result.Truncated = true
			break
		}
		result.Entries = append(result.Entries, DirEntry{Name: row.Name(), Dir: row.IsDir()})
	}
	return json.Marshal(result)
}

func readSessionFile(root *os.Root, path string) (json.RawMessage, error) {
	if !filepath.IsLocal(path) {
		return nil, errors.New("choose a file in this session")
	}
	info, err := root.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("could not read this session file")
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, errors.New("could not open this session file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, SessionFileMax+1))
	if err != nil {
		return nil, errors.New("could not read this session file")
	}
	if len(data) > SessionFileMax {
		return nil, errors.New("this file is larger than the 16 MB transfer limit")
	}
	return json.Marshal(FetchedFile{Name: filepath.Base(path), Bytes: data})
}

func addSessionFile(root *os.Root, file WireFile) (json.RawMessage, error) {
	name, err := attachmentName(file.Name)
	if err != nil {
		return nil, err
	}
	if len(file.Bytes) > SessionFileMax {
		return nil, errors.New("this file is larger than the 16 MB transfer limit")
	}
	const uploads = "Uploads"
	if err := root.Mkdir(uploads, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, errors.New("could not create the session uploads folder")
	}
	path := filepath.Join(uploads, name)
	if err := writeSessionFile(root, path, file.Bytes); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, errors.New("this session already has an upload with that name")
		}
		return nil, err
	}
	return json.Marshal(DepositedFile{Path: path})
}

func writeSessionFile(root *os.Root, path string, data []byte) error {
	f, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = root.Remove(path)
		return errors.New("could not keep the uploaded file")
	}
	return nil
}

// The wire receives names and bytes, and the session chooses every path.
// Keep inputs in the hosted workspace so the sender and other readers can
// open them the same way they open other session files.
func (s *server) keepOrgMessageFiles(message *session.Submission, files []WireFile) (func(bool), error) {
	if len(files) > 10 || len(message.Attachments) > 0 {
		return nil, errors.New("a hosted message can attach up to 10 files")
	}
	names := make([]string, len(files))
	remaining := SessionFileMax
	for i, file := range files {
		name, err := attachmentName(file.Name)
		if err != nil {
			return nil, err
		}
		names[i] = name
		remaining -= len(file.Bytes)
		if remaining < 0 {
			return nil, errors.New("a hosted message can attach up to 16 MB of files in total")
		}
	}
	workspace, _ := s.session.folder()
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, errors.New("could not open the session workspace")
	}
	dir := filepath.Join("Attachments", newClientID())
	if err := root.MkdirAll(dir, 0o700); err != nil {
		root.Close()
		return nil, errors.New("could not create a folder for this message’s attachments")
	}
	finish := func(accepted bool) {
		if !accepted {
			_ = root.RemoveAll(dir)
		}
		_ = root.Close()
	}
	paths := make([]string, 0, len(files))
	seen := make(map[string]bool, len(files))
	for i, file := range files {
		name := names[i]
		path := filepath.Join(dir, name)
		for n := 2; seen[path]; n++ {
			ext := filepath.Ext(name)
			path = filepath.Join(dir, strings.TrimSuffix(name, ext)+"-"+strconv.Itoa(n)+ext)
		}
		seen[path] = true
		if err := writeSessionFile(root, path, file.Bytes); err != nil {
			finish(false)
			return nil, errors.New("could not save a message attachment in this session")
		}
		paths = append(paths, filepath.Join(workspace, path))
		size := int64(len(file.Bytes))
		message.Attachments = append(message.Attachments, session.MessageAttachment{
			ID: strconv.Itoa(i + 1), Kind: "file", Name: name, Path: filepath.ToSlash(path), Bytes: &size,
		})
	}
	if message.Said == nil {
		said := message.Text
		message.Said = &said
	}
	message.Text = AttachedSentence(message.Text, paths)
	return finish, nil
}
