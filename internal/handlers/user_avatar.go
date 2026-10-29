package handlers

import (
	"errors"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/avatarsvc"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/google/uuid"
)

// UploadAvatar godoc
//
//	@ID				UploadAvatar
//	@Summary		Upload the current user's profile picture
//	@Description	Uploads (or replaces) the authenticated user's profile picture. Single-image model: a new upload replaces any previous avatar. Multipart form: "file" (JPEG, PNG, WebP or GIF).
//	@Tags			Users
//	@Accept			mpfd
//	@Produce		json
//	@Security		Bearer
//	@Param			file	formData	file	true	"image to upload"
//	@Success		200	{object}	users.User				"updated user"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		413	{object}	render.ErrorResponse	"Payload Too Large"
//	@Failure		415	{object}	render.ErrorResponse	"Unsupported Media Type"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/me/avatar [post]
func UploadAvatar(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	// Leave headroom for the multipart envelope; the service enforces the exact cap.
	maxBytes := avatarsvc.MaxBytes() + 1<<20
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := r.ParseMultipartForm(maxBytes); err != nil {
		render.TooLarge(w, r, errors.New("file too large or invalid multipart form"))
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		render.BadRequest(w, r, errors.New("missing file field"))
		return
	}
	defer file.Close()

	user, err := avatarsvc.Upload(userID, file)
	if err != nil {
		switch {
		case errors.Is(err, avatarsvc.ErrStorageUnavailable):
			render.Error(w, r, err, "")
		case errors.Is(err, avatarsvc.ErrUnsupportedType):
			render.UnsupportedMediaType(w, r, err)
		case errors.Is(err, avatarsvc.ErrTooLarge):
			render.TooLarge(w, r, err)
		case errors.Is(err, avatarsvc.ErrNotFound):
			w.WriteHeader(http.StatusNotFound)
		default:
			render.Error(w, r, err, "Upload avatar")
		}
		return
	}
	render.JSON(w, r, user)
}

// DownloadAvatar godoc
//
//	@ID				DownloadAvatar
//	@Summary		Download the current user's profile picture
//	@Description	Streams the bytes of the authenticated user's profile picture.
//	@Tags			Users
//	@Produce		octet-stream
//	@Security		Bearer
//	@Success		200	{file}		binary					"file"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/me/avatar [get]
func DownloadAvatar(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	streamAvatar(w, r, userID)
}

// DownloadUserAvatar godoc
//
//	@ID				DownloadUserAvatar
//	@Summary		Download another user's profile picture
//	@Description	Streams the bytes of the given user's profile picture. Available to any authenticated user so avatars can be shown next to names (e.g. the admin users list).
//	@Tags			Users
//	@Produce		octet-stream
//	@Security		Bearer
//	@Param			id	path	string	true	"user id"	format(uuid)
//	@Success		200	{file}		binary					"file"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/users/{id}/avatar [get]
func DownloadUserAvatar(w http.ResponseWriter, r *http.Request) {
	if _, ok := GetUserIDFromContext(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	targetID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	streamAvatar(w, r, targetID)
}

// DeleteAvatar godoc
//
//	@ID				DeleteAvatar
//	@Summary		Remove the current user's profile picture
//	@Description	Removes the authenticated user's profile picture. Idempotent.
//	@Tags			Users
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{string}	string					"OK"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/me/avatar [delete]
func DeleteAvatar(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if err := avatarsvc.Delete(userID); err != nil {
		render.Error(w, r, err, "Delete avatar")
		return
	}
	render.OK(w, r)
}

// streamAvatar writes the given user's avatar bytes, or 404 when there is none.
func streamAvatar(w http.ResponseWriter, r *http.Request, userID uuid.UUID) {
	u, rc, err := avatarsvc.Open(userID)
	if err != nil {
		if errors.Is(err, avatarsvc.ErrNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Open avatar")
		return
	}
	defer rc.Close()

	mime := ""
	if u.AvatarMime != nil {
		mime = *u.AvatarMime
	}
	// Avatars change rarely and the client busts the cache with a version param.
	w.Header().Set("Cache-Control", "private, max-age=300")
	render.StreamReader(w, r, rc, "avatar", mime, -1)
}
