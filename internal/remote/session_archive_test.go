package remote

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSessionArchivePreservesWorkspaceFoldersAndFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"game/Sources", "game/Empty"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{
		"game/Package.swift": "package", "game/Sources/ball.svg": "uncommitted sprite", "preview.html": "preview",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "outside")); err != nil {
		t.Logf("symlink unavailable: %v", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	list := func(_ context.Context, name string) (DirListing, error) {
		var out DirListing
		data, err := listSessionFiles(root, name)
		if err != nil {
			return out, err
		}
		err = json.Unmarshal(data, &out)
		return out, err
	}
	read := func(_ context.Context, name string) (FetchedFile, error) {
		var out FetchedFile
		data, err := readSessionFile(root, name)
		if err != nil {
			return out, err
		}
		err = json.Unmarshal(data, &out)
		return out, err
	}
	for _, folder := range []string{".", "game"} {
		t.Run(folder, func(t *testing.T) {
			var buffer bytes.Buffer
			if err := writeSessionArchive(t.Context(), &buffer, folder, list, read); err != nil {
				t.Fatal(err)
			}
			archive, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
			if err != nil {
				t.Fatal(err)
			}
			got := make(map[string]string)
			for _, entry := range archive.File {
				file, err := entry.Open()
				if err != nil {
					t.Fatal(err)
				}
				data, err := io.ReadAll(file)
				file.Close()
				if err != nil {
					t.Fatal(err)
				}
				got[entry.Name] = string(data)
			}
			want := map[string]string{"game/": "", "game/Empty/": "", "game/Sources/": "",
				"game/Package.swift": "package", "game/Sources/ball.svg": "uncommitted sprite"}
			if folder == "." {
				want["preview.html"] = "preview"
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("files = %v, want %v", got, want)
			}
		})
	}
}

func TestSessionArchiveRefusesIncompleteOrUnsafeListings(t *testing.T) {
	for _, rows := range []DirListing{
		{Truncated: true},
		{Entries: []DirEntry{{Name: "../escape"}}},
		{Entries: []DirEntry{{Name: "D:\\escape"}}},
	} {
		list := func(context.Context, string) (DirListing, error) { return rows, nil }
		read := func(context.Context, string) (FetchedFile, error) {
			t.Fatal("invalid listing should fail before reading any file")
			return FetchedFile{}, nil
		}
		if err := writeSessionArchive(t.Context(), io.Discard, ".", list, read); err == nil {
			t.Fatalf("accepted incomplete or unsafe listing: %+v", rows)
		}
	}
}
