package serve

import (
	"context"
	"errors"
	"net/url"
	"regexp"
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
