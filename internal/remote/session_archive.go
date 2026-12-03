package remote

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
)

// WriteSessionArchive packages files on the desktop through the same
// authorized workspace calls used to browse and download individual files.
func (c *Client) WriteSessionArchive(ctx context.Context, dst io.Writer, folder string) error {
	return writeSessionArchive(ctx, dst, folder,
		func(ctx context.Context, name string) (DirListing, error) {
			return sessionFileCall[DirListing](c, ctx, MethodSessionFiles, ListDirArgs{Path: name})
		},
		func(ctx context.Context, name string) (FetchedFile, error) {
			return sessionFileCall[FetchedFile](c, ctx, MethodSessionFileRead, FetchFileArgs{Path: name})
		})
}

func writeSessionArchive(ctx context.Context, dst io.Writer, folder string,
	list func(context.Context, string) (DirListing, error), read func(context.Context, string) (FetchedFile, error)) error {
	if !fs.ValidPath(folder) || strings.ContainsAny(folder, "\\:\x00") {
		return errors.New("choose a folder in this session")
	}
	archive := zip.NewWriter(dst)
	var addFolder func(string, string) error
	addFolder = func(remoteFolder, archiveFolder string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		rows, err := list(ctx, remoteFolder)
		if err != nil {
			return err
		}
		if rows.Truncated {
			return fmt.Errorf("folder %q has too many entries to download everything at once", remoteFolder)
		}
		if archiveFolder != "." {
			if _, err := archive.Create(archiveFolder + "/"); err != nil {
				return err
			}
		}
		for _, row := range rows.Entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if row.Name == "." || !fs.ValidPath(row.Name) || strings.ContainsAny(row.Name, "/\\:\x00") {
				return fmt.Errorf("file name %q cannot be saved in a portable ZIP", row.Name)
			}
			remoteName, archiveName := path.Join(remoteFolder, row.Name), path.Join(archiveFolder, row.Name)
			if row.Dir {
				if err := addFolder(remoteName, archiveName); err != nil {
					return err
				}
				continue
			}
			file, err := read(ctx, remoteName)
			if err != nil {
				return fmt.Errorf("could not download %q: %w", remoteName, err)
			}
			entry, err := archive.Create(archiveName)
			if err != nil {
				return err
			}
			if _, err := entry.Write(file.Bytes); err != nil {
				return err
			}
		}
		return nil
	}
	if err := addFolder(folder, path.Base(folder)); err != nil {
		return err
	}
	return archive.Close()
}
