package serve

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"unicode/utf8"
)

// ── THE ORGANIZATION LIBRARY'S DRIVE FOLDER ────────────────────────────────
//
// The operator connects their own Google Drive (POST /v1/afi/sources/connect
// with source "drive", read only) and names one folder on the learning
// policy. Learning reads that folder with the operator's grant and nothing
// else of their Drive. A folder the grant cannot read is refused when set.

const orgDriveSource = "drive"

var driveFileID = regexp.MustCompile(`^[A-Za-z0-9_-]{10,128}$`)

var errDriveFolder = errors.New("choose a Drive folder your connected Drive can read")

// orgDriveFolderName reads a folder's name with handle's Drive grant and
// refuses anything that is not a readable folder.
func (h *Handler) orgDriveFolderName(ctx context.Context, handle, folder string) (string, error) {
	if !driveFileID.MatchString(folder) {
		return "", errDriveFolder
	}
	token, err := h.orgDriveToken(ctx, handle)
	if err != nil {
		return "", err
	}
	var meta struct {
		Name     string `json:"name"`
		MimeType string `json:"mimeType"`
		Trashed  bool   `json:"trashed"`
	}
	endpoint := "https://www.googleapis.com/drive/v3/files/" + url.PathEscape(folder) + "?fields=name,mimeType,trashed&supportsAllDrives=true"
	if err := h.afiSourceGET(ctx, endpoint, token, &meta); err != nil || meta.MimeType != "application/vnd.google-apps.folder" || meta.Trashed {
		return "", errDriveFolder
	}
	return meta.Name, nil
}

// orgDriveFileCount counts the folder's readable files (not folders, not
// trashed), up to 1000.
func (h *Handler) orgDriveFileCount(ctx context.Context, handle, folder string) (int, error) {
	token, err := h.orgDriveToken(ctx, handle)
	if err != nil {
		return 0, err
	}
	q := "'" + folder + "' in parents and trashed = false and mimeType != 'application/vnd.google-apps.folder'"
	var list struct {
		Files []struct {
			ID string `json:"id"`
		} `json:"files"`
	}
	endpoint := "https://www.googleapis.com/drive/v3/files?pageSize=1000&fields=files(id)&supportsAllDrives=true&includeItemsFromAllDrives=true&q=" + url.QueryEscape(q)
	if err := h.afiSourceGET(ctx, endpoint, token, &list); err != nil {
		return 0, err
	}
	return len(list.Files), nil
}

func (h *Handler) orgDriveToken(ctx context.Context, handle string) (string, error) {
	all, err := h.config.Store.AfiViewers()
	if err != nil {
		return "", err
	}
	grant := all[handle].Connections[orgDriveSource]
	if grant.ID == "" {
		return "", errDriveFolder
	}
	return h.afiSourceAccess(ctx, handle, orgDriveSource, grant)
}

// orgDriveInput is one Drive file as org learning reads it: its words as
// plain text, named and dated, never the file itself.
type orgDriveInput struct {
	ID       string
	Name     string
	Modified string
	Text     string
}

// Bounds of one Drive sync: files read per pass, and the words kept of each.
const (
	orgDriveSyncFiles = 200
	orgDriveFileBytes = 256 << 10
)

// orgDriveExport says how a Drive file becomes text: Google Docs, Sheets and
// Slides export as text/plain or text/csv; plain-text and markdown files are
// read as they are. Anything else (PDFs, images, binaries) is skipped.
func orgDriveExport(id, mime string) (string, bool) {
	base := "https://www.googleapis.com/drive/v3/files/" + url.PathEscape(id)
	switch mime {
	case "application/vnd.google-apps.document", "application/vnd.google-apps.presentation":
		return base + "/export?mimeType=" + url.QueryEscape("text/plain"), true
	case "application/vnd.google-apps.spreadsheet":
		return base + "/export?mimeType=" + url.QueryEscape("text/csv"), true
	case "text/plain", "text/markdown", "text/csv", "text/x-markdown":
		return base + "?alt=media&supportsAllDrives=true", true
	}
	return "", false
}

// orgDriveInputs reads the policy folder's text files with handle's grant
// and nothing else of their Drive: newest first, at most orgDriveSyncFiles,
// each at most orgDriveFileBytes. A file that cannot be read or is too long
// is skipped rather than cut, so learning never reads half a document.
func (h *Handler) orgDriveInputs(ctx context.Context, handle, folder string) ([]orgDriveInput, error) {
	if !driveFileID.MatchString(folder) {
		return nil, errDriveFolder
	}
	token, err := h.orgDriveToken(ctx, handle)
	if err != nil {
		return nil, err
	}
	q := "'" + folder + "' in parents and trashed = false and mimeType != 'application/vnd.google-apps.folder'"
	var list struct {
		Files []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			MimeType string `json:"mimeType"`
			Modified string `json:"modifiedTime"`
		} `json:"files"`
	}
	endpoint := "https://www.googleapis.com/drive/v3/files?pageSize=" + strconv.Itoa(orgDriveSyncFiles) + "&orderBy=modifiedTime%20desc&fields=files(id,name,mimeType,modifiedTime)&supportsAllDrives=true&includeItemsFromAllDrives=true&q=" + url.QueryEscape(q)
	if err := h.afiSourceGET(ctx, endpoint, token, &list); err != nil {
		return nil, err
	}
	out := []orgDriveInput{}
	for _, f := range list.Files {
		if !driveFileID.MatchString(f.ID) {
			continue
		}
		read, ok := orgDriveExport(f.ID, f.MimeType)
		if !ok {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, read, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Authorization", "Bearer "+token)
		body, err := h.afiSourceBody(req, orgDriveFileBytes)
		if err != nil || !utf8.Valid(body) || len(bytes.TrimSpace(body)) == 0 {
			continue
		}
		out = append(out, orgDriveInput{ID: f.ID, Name: f.Name, Modified: f.Modified, Text: string(body)})
	}
	return out, nil
}
