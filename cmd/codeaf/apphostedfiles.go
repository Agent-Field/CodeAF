package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/remote"
)

func (b *appBackend) HostedFiles(ask appwire.HostedFileAsk) (appwire.HostedFileResult, error) {
	var out appwire.HostedFileResult
	a, err := b.find(ask.ID)
	if err != nil {
		return out, err
	}
	if ask.Action == "archive" {
		// A larger download does not hold the agent's gate. Closing the chat
		// can release the wire and abort the download just like a failed read.
		link, err := b.hostedArchiveLink(a)
		if err != nil {
			return out, err
		}
		return out, saveHostedArchive(link, ask)
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	live, err := b.ensureHosted(a)
	if err != nil {
		return out, err
	}
	link := live.conn.hosted
	switch ask.Action {
	case "list":
		rows, err := link.client.SessionFiles(ask.Path)
		if err != nil {
			return out, link.wireError(err)
		}
		out.Truncated = rows.Truncated
		for _, row := range rows.Entries {
			out.Entries = append(out.Entries, appwire.HostedFileEntry{Name: row.Name, Dir: row.Dir})
		}
	case "preview":
		file, err := link.client.SessionFileRead(ask.Path)
		if err != nil {
			return out, link.wireError(err)
		}
		switch mime := http.DetectContentType(file.Bytes); mime {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
			out.Image, out.ImageType = file.Bytes, mime
		default:
			return out, appwire.Errorf(appwire.CodeBadParams, "This file cannot be previewed as an image.")
		}
	case "upload":
		data, err := readSelectedSessionFile(ask.LocalPath)
		if err != nil {
			return out, err
		}
		if _, err := link.client.SessionFileAdd(filepath.Base(ask.LocalPath), data); err != nil {
			return out, link.wireError(err)
		}
	case "save":
		if !filepath.IsAbs(ask.LocalPath) {
			return out, appwire.Errorf(appwire.CodeBadParams, "Choose where to save the file.")
		}
		file, err := link.client.SessionFileRead(ask.Path)
		if err != nil {
			return out, link.wireError(err)
		}
		if err := saveSelectedSessionFile(ask.LocalPath, file.Bytes); err != nil {
			return out, appwire.Errorf(appwire.CodeBadParams, "Could not save the session file at the selected location.")
		}
	default:
		return out, appwire.Errorf(appwire.CodeBadParams, "Choose a session file action.")
	}
	return out, nil
}

func (b *appBackend) hostedArchiveLink(a *appAgent) (*appHostedLink, error) {
	a.gate.Lock()
	defer a.gate.Unlock()
	live, err := b.ensureHosted(a)
	if err != nil {
		return nil, err
	}
	return live.conn.hosted, nil
}

func readSelectedSessionFile(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, appwire.Errorf(appwire.CodeBadParams, "Choose a file from this computer.")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, appwire.Errorf(appwire.CodeBadParams, "Could not read the selected file.")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, appwire.Errorf(appwire.CodeBadParams, "Could not open the selected file.")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, remote.SessionFileMax+1))
	if err != nil {
		return nil, appwire.Errorf(appwire.CodeBadParams, "Could not read the selected file.")
	}
	if len(data) > remote.SessionFileMax {
		return nil, appwire.Errorf(appwire.CodeBadParams, "This file is larger than the 16 MB transfer limit.")
	}
	return data, nil
}

func saveSelectedSessionFile(path string, data []byte) error {
	return writeSelectedSessionFile(path, func(dst io.Writer) error {
		_, err := dst.Write(data)
		return err
	})
}

func saveHostedArchive(link *appHostedLink, ask appwire.HostedFileAsk) error {
	if !filepath.IsAbs(ask.LocalPath) {
		return appwire.Errorf(appwire.CodeBadParams, "Choose where to save the ZIP.")
	}
	// Finish or discard the temporary file before the desktop's RPC deadline.
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	return writeSelectedSessionFile(ask.LocalPath, func(dst io.Writer) error {
		return link.wireError(link.client.WriteSessionArchive(ctx, dst, ask.Path))
	})
}

func writeSelectedSessionFile(path string, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".workaf-download-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := write(f)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
