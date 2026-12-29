package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/logosvc"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"go.uber.org/zap"
)

// renderLogoError maps logo/lock domain errors to HTTP responses.
func renderLogoError(w http.ResponseWriter, r *http.Request, err error, ctx string) {
	switch {
	case errors.Is(err, purchases.ErrSharedReferenceNotFound),
		errors.Is(err, purchases.ErrSharedReferenceLogoNotFound):
		w.WriteHeader(http.StatusNotFound)
	case errors.Is(err, purchases.ErrSharedReferenceLocked):
		render.Forbidden(w, r, err)
	case errors.Is(err, purchases.ErrLogoExists):
		render.Conflict(w, r, err)
	case errors.Is(err, purchases.ErrLogoUnsupportedType),
		errors.Is(err, purchases.ErrLogoTooLarge):
		render.BadRequest(w, r, err)
	default:
		render.Error(w, r, err, ctx)
	}
}

// readLogoFile parses the multipart body and returns the uploaded "file" reader.
func readLogoFile(w http.ResponseWriter, r *http.Request) (io.ReadCloser, bool) {
	maxBytes := maxUploadBytes()
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := r.ParseMultipartForm(maxBytes); err != nil {
		render.BadRequest(w, r, errors.New("file too large or invalid multipart form"))
		return nil, false
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		render.BadRequest(w, r, errors.New("missing file field"))
		return nil, false
	}
	return file, true
}

// serveLogoInline streams a logo's bytes for inline (<img>) rendering under
// hardening headers. SVG scripts do not execute via <img>; nosniff + a strict CSP
// guard against other embedding paths.
func serveLogoInline(w http.ResponseWriter, ref purchases.SharedReference, rc io.Reader) {
	w.Header().Set("Content-Type", ref.LogoMimeType)
	if ref.LogoSizeBytes > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(ref.LogoSizeBytes, 10))
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("Cache-Control", "private, max-age=300")
	if _, err := io.Copy(w, rc); err != nil {
		zap.L().Warn("serveLogoInline copy failed", zap.Error(err))
	}
}

// UploadSharedReferenceLogo godoc
//
//	@ID				UploadSharedReferenceLogo
//	@Summary		Provide a logo for a shared reference
//	@Description	Uploads a logo (SVG or PNG/JPEG/GIF) for a shared reference. Any authenticated user may provide one, but only if the reference is not locked and does not already have a logo — otherwise an admin manages it. Multipart form: "file".
//	@Tags			Purchases, References
//	@Accept			mpfd
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string	true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Param			id		path		string	true	"reference id"	format(uuid)
//	@Param			file	formData	file	true	"logo file (svg/png/jpeg/gif)"
//	@Success		200	{object}	purchases.SharedReference	"reference with logo"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		403	{object}	render.ErrorResponse	"Forbidden (locked)"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		409	{object}	render.ErrorResponse	"Conflict (already has a logo)"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/shared-references/{kind}/{id}/logo [post]
func UploadSharedReferenceLogo(w http.ResponseWriter, r *http.Request) {
	if _, ok := GetUserIDFromContext(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	kind, ok := parseSharedKind(w, r)
	if !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	// User guards: the reference must exist, match the path kind, be unlocked and
	// not already have a logo (past that point, only an admin may replace it).
	ref, found, err := purchases.R().GetSharedReference(id)
	if err != nil {
		render.Error(w, r, err, "Get shared reference")
		return
	}
	if !found || ref.Kind != kind {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if ref.Locked {
		render.Forbidden(w, r, purchases.ErrSharedReferenceLocked)
		return
	}
	if ref.HasLogo {
		render.Conflict(w, r, purchases.ErrLogoExists)
		return
	}

	file, ok := readLogoFile(w, r)
	if !ok {
		return
	}
	defer file.Close()

	updated, err := logosvc.Upload(id, file)
	if err != nil {
		renderLogoError(w, r, err, "Upload shared reference logo")
		return
	}
	render.JSON(w, r, updated)
}

// GetSharedReferenceLogo godoc
//
//	@ID				GetSharedReferenceLogo
//	@Summary		Get a shared reference logo
//	@Description	Streams the logo bytes of a shared reference, for inline rendering.
//	@Tags			Purchases, References
//	@Produce		image/*
//	@Security		Bearer
//	@Param			kind	path	string	true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Param			id		path	string	true	"reference id"	format(uuid)
//	@Success		200	{file}		binary					"logo"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/shared-references/{kind}/{id}/logo [get]
func GetSharedReferenceLogo(w http.ResponseWriter, r *http.Request) {
	if _, ok := GetUserIDFromContext(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if _, ok := parseSharedKind(w, r); !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	ref, rc, err := logosvc.Open(id)
	if err != nil {
		renderLogoError(w, r, err, "Open shared reference logo")
		return
	}
	defer rc.Close()
	serveLogoInline(w, ref, rc)
}

// AdminUploadSharedReferenceLogo godoc
//
//	@ID				AdminUploadSharedReferenceLogo
//	@Summary		Upload/replace a shared reference logo (admin)
//	@Description	Uploads or replaces the logo of a shared reference, bypassing the lock. (Permission: <b>admin.references.update</b>) Multipart form: "file".
//	@Tags			Security, References
//	@Accept			mpfd
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string	true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Param			id		path		string	true	"reference id"	format(uuid)
//	@Param			file	formData	file	true	"logo file (svg/png/jpeg/gif)"
//	@Success		200	{object}	purchases.SharedReference	"reference with logo"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/references/{kind}/{id}/logo [post]
func AdminUploadSharedReferenceLogo(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.references.update") {
		return
	}
	if _, ok := parseSharedKind(w, r); !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	file, ok := readLogoFile(w, r)
	if !ok {
		return
	}
	defer file.Close()

	updated, err := logosvc.Upload(id, file)
	if err != nil {
		renderLogoError(w, r, err, "Admin upload shared reference logo")
		return
	}
	render.JSON(w, r, updated)
}

// AdminDeleteSharedReferenceLogo godoc
//
//	@ID				AdminDeleteSharedReferenceLogo
//	@Summary		Delete a shared reference logo (admin)
//	@Description	Removes the logo of a shared reference. (Permission: <b>admin.references.update</b>)
//	@Tags			Security, References
//	@Security		Bearer
//	@Param			kind	path	string	true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Param			id		path	string	true	"reference id"	format(uuid)
//	@Success		204
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/references/{kind}/{id}/logo [delete]
func AdminDeleteSharedReferenceLogo(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.references.update") {
		return
	}
	if _, ok := parseSharedKind(w, r); !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	if err := logosvc.Delete(id); err != nil {
		renderLogoError(w, r, err, "Admin delete shared reference logo")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sharedReferenceLockInput is the lock/unlock payload.
type sharedReferenceLockInput struct {
	Locked bool `json:"locked"`
}

// AdminSetSharedReferenceLocked godoc
//
//	@ID				AdminSetSharedReferenceLocked
//	@Summary		Lock or unlock a shared reference (admin)
//	@Description	Locks (or unlocks) a shared reference. While locked, users can no longer mutate it (e.g. provide/replace its logo); admins keep full control. (Permission: <b>admin.references.update</b>)
//	@Tags			Security, References
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			kind	path		string						true	"shared reference kind"	Enums(brand, platform, broker, payment_method)
//	@Param			id		path		string						true	"reference id"	format(uuid)
//	@Param			request	body		sharedReferenceLockInput	true	"locked flag"
//	@Success		200	{object}	purchases.SharedReference	"updated reference"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/references/{kind}/{id}/lock [put]
func AdminSetSharedReferenceLocked(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, "admin.references.update") {
		return
	}
	kind, ok := parseSharedKind(w, r)
	if !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}

	var in sharedReferenceLockInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		zap.L().Warn("Shared reference lock json decode", zap.Error(err))
		render.BadRequest(w, r, nil)
		return
	}

	if err := purchases.R().SetSharedReferenceLocked(id, in.Locked); err != nil {
		renderLogoError(w, r, err, "Admin set shared reference lock")
		return
	}

	ref, found, err := purchases.R().GetSharedReference(id)
	if err != nil {
		render.Error(w, r, err, "Get shared reference")
		return
	}
	if !found || ref.Kind != kind {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	render.JSON(w, r, ref)
}
