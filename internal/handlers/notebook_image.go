package handlers

import (
	"bytes"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/logosvc"
	"github.com/Zapharaos/purch-backend/internal/notebooks"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/storage"
)

// UploadNotebookImage godoc
//
//	@ID				UploadNotebookImage
//	@Summary		Upload/replace the cover image of a notebook
//	@Description	Multipart form: "file" (SVG, PNG, JPEG or GIF).
//	@Tags			Notebooks
//	@Accept			mpfd
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string	true	"notebook id"	format(uuid)
//	@Param			file	formData	file	true	"image file (svg/png/jpeg/gif)"
//	@Success		204
//	@Router			/api/v1/user/notebooks/{id}/image [post]
func UploadNotebookImage(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	if storage.R() == nil {
		render.Error(w, r, logosvc.ErrStorageUnavailable, "Upload notebook image")
		return
	}
	if _, found, err := notebooks.R().Get(userID, id); err != nil || !found {
		if err == nil {
			err = notebooks.ErrNotFound
		}
		notebookError(w, r, err, "Upload notebook image")
		return
	}
	file, ok := readLogoFile(w, r)
	if !ok {
		return
	}
	defer file.Close()
	data, mimeType, ext, err := logosvc.ReadValidated(file)
	if err != nil {
		renderLogoError(w, r, err, "Upload notebook image")
		return
	}
	key := "notebook-images/" + userID.String() + "/" + id.String() + ext
	if _, err := storage.R().Save(key, bytes.NewReader(data)); err != nil {
		render.Error(w, r, err, "Upload notebook image")
		return
	}
	prev, err := notebooks.R().SetImage(userID, id, key, mimeType)
	if err != nil {
		logosvc.CleanupBlob(key)
		notebookError(w, r, err, "Upload notebook image")
		return
	}
	if prev != "" && prev != key {
		logosvc.CleanupBlob(prev)
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetNotebookImage godoc
//
//	@ID			GetNotebookImage
//	@Summary	Download the cover image of a notebook
//	@Tags		Notebooks
//	@Produce	octet-stream
//	@Security	Bearer
//	@Param		id	path		string	true	"notebook id"	format(uuid)
//	@Success	200	{file}		binary
//	@Router		/api/v1/user/notebooks/{id}/image [get]
func GetNotebookImage(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	nb, found, err := notebooks.R().Get(userID, id)
	if err != nil {
		notebookError(w, r, err, "Get notebook image")
		return
	}
	if !found || nb.ImageStorageKey == "" || storage.R() == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	rc, err := storage.R().Open(nb.ImageStorageKey)
	if err != nil {
		render.Error(w, r, err, "Get notebook image")
		return
	}
	defer rc.Close()
	serveLogoInline(w, purchases.SharedReference{LogoMimeType: nb.ImageMimeType}, rc)
}

// DeleteNotebookImage godoc
//
//	@ID			DeleteNotebookImage
//	@Summary	Remove the cover image of a notebook
//	@Tags		Notebooks
//	@Security	Bearer
//	@Param		id	path	string	true	"notebook id"	format(uuid)
//	@Success	204
//	@Router		/api/v1/user/notebooks/{id}/image [delete]
func DeleteNotebookImage(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := notebookOwner(w, r)
	if !ok {
		return
	}
	prev, err := notebooks.R().SetImage(userID, id, "", "")
	if err != nil {
		notebookError(w, r, err, "Delete notebook image")
		return
	}
	if prev != "" && storage.R() != nil {
		logosvc.CleanupBlob(prev)
	}
	w.WriteHeader(http.StatusNoContent)
}
