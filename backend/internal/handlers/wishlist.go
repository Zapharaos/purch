package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/linkpreview"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/Zapharaos/purch-backend/internal/wishlists"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// linkFetcher fetches pages for link previews (SSRF-protected).
var linkFetcher = linkpreview.New(linkpreview.Options{})

// wishlistError maps wishlist domain errors to HTTP responses.
func wishlistError(w http.ResponseWriter, r *http.Request, err error, op string) {
	switch {
	case errors.Is(err, wishlists.ErrNotFound), errors.Is(err, wishlists.ErrItemNotFound),
		errors.Is(err, wishlists.ErrSectionNotFound), errors.Is(err, wishlists.ErrNotReserved),
		errors.Is(err, wishlists.ErrImageNotFound), errors.Is(err, wishlists.ErrPurchaseNotFound):
		render.NotFound(w, r, err)
	case errors.Is(err, wishlists.ErrAlreadyReserved), errors.Is(err, wishlists.ErrItemNotReservable),
		errors.Is(err, wishlists.ErrNotEnoughLeft), errors.Is(err, wishlists.ErrWishlistEnded),
		errors.Is(err, wishlists.ErrAlreadyPurchased):
		render.Conflict(w, r, err)
	case errors.Is(err, wishlists.ErrItemOrder), errors.Is(err, wishlists.ErrSectionOrder),
		errors.Is(err, wishlists.ErrPreviewImage), errors.Is(err, purchases.ErrReferenceNotOwned):
		render.BadRequest(w, r, err)
	case errors.Is(err, wishlists.ErrImageType):
		render.UnsupportedMediaType(w, r, err)
	case errors.Is(err, wishlists.ErrImageTooLarge):
		render.TooLarge(w, r, err)
	default:
		render.Error(w, r, err, op)
	}
}

// wishlistOwner parses {id} for an authenticated user.
func wishlistOwner(w http.ResponseWriter, r *http.Request) (userID, wishlistID uuid.UUID, ok bool) {
	userID, ok = GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	wishlistID, ok = ParseParamUUID(w, r, "id")
	return
}

func renderWishlistDetail(w http.ResponseWriter, r *http.Request, userID, id uuid.UUID, op string) {
	detail, found, err := wishlists.LoadDetail(userID, id)
	if err != nil {
		wishlistError(w, r, err, op)
		return
	}
	if !found {
		render.NotFound(w, r, wishlists.ErrNotFound)
		return
	}
	render.JSON(w, r, detail)
}

// decodeValid decodes a JSON body, normalizes and validates it.
func decodeValid[T any, P interface {
	*T
	Normalize()
	IsValid() (bool, error)
}](w http.ResponseWriter, r *http.Request) (T, bool) {
	var in T
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return in, false
	}
	P(&in).Normalize()
	if ok, err := P(&in).IsValid(); !ok {
		render.BadRequest(w, r, err)
		return in, false
	}
	return in, true
}

// adoptPreview attaches a link-preview image to a freshly saved item. The item
// is already saved, so a failure only loses the image.
func adoptPreview(userID, wishlistID, itemID uuid.UUID, previewID string) {
	if previewID == "" {
		return
	}
	if err := wishlists.AdoptPreviewImage(userID, wishlistID, itemID, previewID); err != nil {
		zap.L().Warn("wishlists: preview image not adopted", zap.Error(err))
	}
}

// ── Wishlists ────────────────────────────────────────────────────────────────

// ListWishlists godoc
//
//	@ID				ListWishlists
//	@Summary		List your wishlists
//	@Tags			Wishlists
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{array}		wishlists.Wishlist
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/wishlists [get]
func ListWishlists(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	out, err := wishlists.R().List(userID)
	if err != nil {
		render.Error(w, r, err, "ListWishlists")
		return
	}
	render.JSON(w, r, out)
}

// CreateWishlist godoc
//
//	@ID				CreateWishlist
//	@Summary		Create a wishlist
//	@Tags			Wishlists
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body		wishlists.Input	true	"wishlist"
//	@Success		200		{object}	wishlists.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Router			/api/v1/user/wishlists [post]
func CreateWishlist(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	in, ok := decodeValid[wishlists.Input](w, r)
	if !ok {
		return
	}
	id, err := wishlists.R().Create(userID, in)
	if err != nil {
		render.Error(w, r, err, "CreateWishlist")
		return
	}
	renderWishlistDetail(w, r, userID, id, "CreateWishlist.Get")
}

// GetWishlist godoc
//
//	@ID				GetWishlist
//	@Summary		Get a wishlist with its sections and items
//	@Description	Owner view: contributions are only included when the surprise mode is off (showReservations).
//	@Tags			Wishlists
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"wishlist id"
//	@Success		200	{object}	wishlists.Detail
//	@Failure		404	{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id} [get]
func GetWishlist(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	renderWishlistDetail(w, r, userID, id, "GetWishlist")
}

// UpdateWishlist godoc
//
//	@ID				UpdateWishlist
//	@Summary		Update a wishlist's settings
//	@Tags			Wishlists
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string			true	"wishlist id"
//	@Param			body	body		wishlists.Input	true	"wishlist"
//	@Success		200		{object}	wishlists.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id} [put]
func UpdateWishlist(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	in, ok := decodeValid[wishlists.Input](w, r)
	if !ok {
		return
	}
	if err := wishlists.R().Update(userID, id, in); err != nil {
		wishlistError(w, r, err, "UpdateWishlist")
		return
	}
	renderWishlistDetail(w, r, userID, id, "UpdateWishlist.Get")
}

// DeleteWishlist godoc
//
//	@ID				DeleteWishlist
//	@Summary		Delete a wishlist
//	@Tags			Wishlists
//	@Security		Bearer
//	@Param			id	path	string	true	"wishlist id"
//	@Success		204
//	@Failure		404	{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id} [delete]
func DeleteWishlist(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	keys, err := wishlists.R().Delete(userID, id)
	if err != nil {
		wishlistError(w, r, err, "DeleteWishlist")
		return
	}
	wishlists.CleanupBlobs(keys...)
	w.WriteHeader(http.StatusNoContent)
}

// RegenerateWishlistShareToken godoc
//
//	@ID				RegenerateWishlistShareToken
//	@Summary		Regenerate the share link (old links stop working)
//	@Tags			Wishlists
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"wishlist id"
//	@Success		200	{object}	wishlists.Detail
//	@Failure		404	{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id}/share/regenerate [post]
func RegenerateWishlistShareToken(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	if err := wishlists.R().RegenerateToken(userID, id); err != nil {
		wishlistError(w, r, err, "RegenerateWishlistShareToken")
		return
	}
	renderWishlistDetail(w, r, userID, id, "RegenerateWishlistShareToken.Get")
}

// ── Sections ─────────────────────────────────────────────────────────────────

// CreateWishlistSection godoc
//
//	@ID				CreateWishlistSection
//	@Summary		Add a section to a wishlist
//	@Tags			Wishlists
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string					true	"wishlist id"
//	@Param			body	body		wishlists.SectionInput	true	"section"
//	@Success		200		{object}	wishlists.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id}/sections [post]
func CreateWishlistSection(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	in, ok := decodeValid[wishlists.SectionInput](w, r)
	if !ok {
		return
	}
	if _, err := wishlists.R().CreateSection(userID, id, in); err != nil {
		wishlistError(w, r, err, "CreateWishlistSection")
		return
	}
	renderWishlistDetail(w, r, userID, id, "CreateWishlistSection.Get")
}

// UpdateWishlistSection godoc
//
//	@ID				UpdateWishlistSection
//	@Summary		Rename / describe a section
//	@Tags			Wishlists
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id			path		string					true	"wishlist id"
//	@Param			sectionId	path		string					true	"section id"
//	@Param			body		body		wishlists.SectionInput	true	"section"
//	@Success		200			{object}	wishlists.Detail
//	@Failure		400			{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404			{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id}/sections/{sectionId} [put]
func UpdateWishlistSection(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	sectionID, ok := ParseParamUUID(w, r, "sectionId")
	if !ok {
		return
	}
	in, ok := decodeValid[wishlists.SectionInput](w, r)
	if !ok {
		return
	}
	if err := wishlists.R().UpdateSection(userID, id, sectionID, in); err != nil {
		wishlistError(w, r, err, "UpdateWishlistSection")
		return
	}
	renderWishlistDetail(w, r, userID, id, "UpdateWishlistSection.Get")
}

// DeleteWishlistSection godoc
//
//	@ID				DeleteWishlistSection
//	@Summary		Delete a section (its items stay, without section)
//	@Tags			Wishlists
//	@Produce		json
//	@Security		Bearer
//	@Param			id			path		string	true	"wishlist id"
//	@Param			sectionId	path		string	true	"section id"
//	@Success		200			{object}	wishlists.Detail
//	@Failure		404			{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id}/sections/{sectionId} [delete]
func DeleteWishlistSection(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	sectionID, ok := ParseParamUUID(w, r, "sectionId")
	if !ok {
		return
	}
	key, err := wishlists.R().DeleteSection(userID, id, sectionID)
	if err != nil {
		wishlistError(w, r, err, "DeleteWishlistSection")
		return
	}
	if key != nil {
		wishlists.CleanupBlobs(*key)
	}
	renderWishlistDetail(w, r, userID, id, "DeleteWishlistSection.Get")
}

// ReorderWishlistSections godoc
//
//	@ID				ReorderWishlistSections
//	@Summary		Reorder a wishlist's sections
//	@Tags			Wishlists
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string					true	"wishlist id"
//	@Param			body	body		wishlists.SectionOrder	true	"full ordered list of section ids"
//	@Success		200		{object}	wishlists.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Router			/api/v1/user/wishlists/{id}/sections/order [put]
func ReorderWishlistSections(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	var in wishlists.SectionOrder
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	if err := wishlists.R().ReorderSections(userID, id, in.SectionIDs); err != nil {
		wishlistError(w, r, err, "ReorderWishlistSections")
		return
	}
	renderWishlistDetail(w, r, userID, id, "ReorderWishlistSections.Get")
}

// ── Items ────────────────────────────────────────────────────────────────────

// CreateWishlistItem godoc
//
//	@ID				CreateWishlistItem
//	@Summary		Add an item to a wishlist
//	@Tags			Wishlists
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string				true	"wishlist id"
//	@Param			body	body		wishlists.ItemInput	true	"item"
//	@Success		200		{object}	wishlists.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id}/items [post]
func CreateWishlistItem(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	in, ok := decodeValid[wishlists.ItemInput](w, r)
	if !ok {
		return
	}
	itemID, err := wishlists.R().CreateItem(userID, id, in)
	if err != nil {
		wishlistError(w, r, err, "CreateWishlistItem")
		return
	}
	adoptPreview(userID, id, itemID, in.PreviewImageID)
	go utils.Safely("favicon", func() { ensureFavicon(in.Link, "") })
	renderWishlistDetail(w, r, userID, id, "CreateWishlistItem.Get")
}

// UpdateWishlistItem godoc
//
//	@ID				UpdateWishlistItem
//	@Summary		Update a wishlist item
//	@Tags			Wishlists
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string				true	"wishlist id"
//	@Param			itemId	path		string				true	"item id"
//	@Param			body	body		wishlists.ItemInput	true	"item"
//	@Success		200		{object}	wishlists.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id}/items/{itemId} [put]
func UpdateWishlistItem(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	itemID, ok := ParseParamUUID(w, r, "itemId")
	if !ok {
		return
	}
	in, ok := decodeValid[wishlists.ItemInput](w, r)
	if !ok {
		return
	}
	if err := wishlists.R().UpdateItem(userID, id, itemID, in); err != nil {
		wishlistError(w, r, err, "UpdateWishlistItem")
		return
	}
	adoptPreview(userID, id, itemID, in.PreviewImageID)
	go utils.Safely("favicon", func() { ensureFavicon(in.Link, "") })
	renderWishlistDetail(w, r, userID, id, "UpdateWishlistItem.Get")
}

// DeleteWishlistItem godoc
//
//	@ID				DeleteWishlistItem
//	@Summary		Remove an item from a wishlist
//	@Tags			Wishlists
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string	true	"wishlist id"
//	@Param			itemId	path		string	true	"item id"
//	@Success		200		{object}	wishlists.Detail
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id}/items/{itemId} [delete]
func DeleteWishlistItem(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	itemID, ok := ParseParamUUID(w, r, "itemId")
	if !ok {
		return
	}
	key, err := wishlists.R().DeleteItem(userID, id, itemID)
	if err != nil {
		wishlistError(w, r, err, "DeleteWishlistItem")
		return
	}
	if key != nil {
		wishlists.CleanupBlobs(*key)
	}
	renderWishlistDetail(w, r, userID, id, "DeleteWishlistItem.Get")
}

// ReorderWishlistItems godoc
//
//	@ID				ReorderWishlistItems
//	@Summary		Reorder a wishlist's items
//	@Tags			Wishlists
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string				true	"wishlist id"
//	@Param			body	body		wishlists.ItemOrder	true	"full ordered list of item ids"
//	@Success		200		{object}	wishlists.Detail
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Router			/api/v1/user/wishlists/{id}/items/order [put]
func ReorderWishlistItems(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	var in wishlists.ItemOrder
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	if err := wishlists.R().ReorderItems(userID, id, in.ItemIDs); err != nil {
		wishlistError(w, r, err, "ReorderWishlistItems")
		return
	}
	renderWishlistDetail(w, r, userID, id, "ReorderWishlistItems.Get")
}

// PurchaseWishlistItem godoc
//
//	@ID				PurchaseWishlistItem
//	@Summary		Record the purchase of a wishlist item
//	@Description	Creates a purchase from the item (label, price × quantity, link, today) and marks the item as bought.
//	@Tags			Wishlists
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string	true	"wishlist id"
//	@Param			itemId	path		string	true	"item id"
//	@Success		200		{object}	wishlists.PurchaseResult
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Failure		409		{object}	render.ErrorResponse	"Already purchased"
//	@Router			/api/v1/user/wishlists/{id}/items/{itemId}/purchase [post]
func PurchaseWishlistItem(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	itemID, ok := ParseParamUUID(w, r, "itemId")
	if !ok {
		return
	}
	purchaseID, err := wishlists.PurchaseItem(userID, id, itemID)
	if err != nil {
		wishlistError(w, r, err, "PurchaseWishlistItem")
		return
	}
	detail, _, err := wishlists.LoadDetail(userID, id)
	if err != nil {
		wishlistError(w, r, err, "PurchaseWishlistItem.Get")
		return
	}
	render.JSON(w, r, wishlists.PurchaseResult{PurchaseID: purchaseID, Detail: detail})
}

// AddWishlistItemFromPurchase godoc
//
//	@ID				AddWishlistItemFromPurchase
//	@Summary		Copy one of your purchases into a wishlist
//	@Tags			Wishlists
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string						true	"wishlist id"
//	@Param			body	body		wishlists.FromPurchaseInput	true	"purchase"
//	@Success		200		{object}	wishlists.Detail
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id}/items/from-purchase [post]
func AddWishlistItemFromPurchase(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	var in wishlists.FromPurchaseInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.PurchaseID == uuid.Nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	if _, err := wishlists.ItemFromPurchase(userID, id, in); err != nil {
		wishlistError(w, r, err, "AddWishlistItemFromPurchase")
		return
	}
	renderWishlistDetail(w, r, userID, id, "AddWishlistItemFromPurchase.Get")
}

// ── Images ───────────────────────────────────────────────────────────────────

// imageTarget parses {kind}/{refId} (refId = the wishlist id for the cover).
func imageTarget(w http.ResponseWriter, r *http.Request, wishlistID uuid.UUID) (wishlists.ImageTarget, bool) {
	kind := wishlists.ImageKind(chi.URLParam(r, "kind"))
	if kind != wishlists.ImageCover && kind != wishlists.ImageSection && kind != wishlists.ImageItem {
		render.BadRequest(w, r, errors.New("invalid kind"))
		return wishlists.ImageTarget{}, false
	}
	refID, ok := ParseParamUUID(w, r, "refId")
	if !ok {
		return wishlists.ImageTarget{}, false
	}
	return wishlists.ImageTarget{Kind: kind, WishlistID: wishlistID, RefID: refID}, true
}

func streamWishlistImage(w http.ResponseWriter, r *http.Request, ref wishlists.ImageRef, rc interface {
	Read([]byte) (int, error)
	Close() error
}) {
	defer rc.Close()
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	render.StreamReader(w, r, rc, "image", ref.Mime, -1)
}

// UploadWishlistImage godoc
//
//	@ID				UploadWishlistImage
//	@Summary		Upload a wishlist image (cover, section or item)
//	@Description	kind is cover (refId = the wishlist id), section or item. Replaces the previous image.
//	@Tags			Wishlists
//	@Accept			mpfd
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string	true	"wishlist id"
//	@Param			kind	path		string	true	"cover, section or item"	Enums(cover, section, item)
//	@Param			refId	path		string	true	"wishlist, section or item id"
//	@Param			file	formData	file	true	"image to upload"
//	@Success		200		{object}	wishlists.Detail
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Failure		413		{object}	render.ErrorResponse	"Too large"
//	@Failure		415		{object}	render.ErrorResponse	"Unsupported type"
//	@Router			/api/v1/user/wishlists/{id}/images/{kind}/{refId} [post]
func UploadWishlistImage(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	t, ok := imageTarget(w, r, id)
	if !ok {
		return
	}
	maxBytes := wishlists.MaxImageBytes() + 1<<20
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
	if err := wishlists.UploadImage(userID, t, file); err != nil {
		wishlistError(w, r, err, "UploadWishlistImage")
		return
	}
	renderWishlistDetail(w, r, userID, id, "UploadWishlistImage.Get")
}

// GetWishlistImage godoc
//
//	@ID				GetWishlistImage
//	@Summary		Download a wishlist image
//	@Tags			Wishlists
//	@Produce		octet-stream
//	@Security		Bearer
//	@Param			id		path	string	true	"wishlist id"
//	@Param			kind	path	string	true	"cover, section or item"	Enums(cover, section, item)
//	@Param			refId	path	string	true	"wishlist, section or item id"
//	@Success		200		{file}	binary	"image"
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id}/images/{kind}/{refId} [get]
func GetWishlistImage(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	t, ok := imageTarget(w, r, id)
	if !ok {
		return
	}
	ref, rc, err := wishlists.OpenImage(userID, t)
	if err != nil {
		wishlistError(w, r, err, "GetWishlistImage")
		return
	}
	streamWishlistImage(w, r, ref, rc)
}

// DeleteWishlistImage godoc
//
//	@ID				DeleteWishlistImage
//	@Summary		Remove a wishlist image
//	@Tags			Wishlists
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string	true	"wishlist id"
//	@Param			kind	path		string	true	"cover, section or item"	Enums(cover, section, item)
//	@Param			refId	path		string	true	"wishlist, section or item id"
//	@Success		200		{object}	wishlists.Detail
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/user/wishlists/{id}/images/{kind}/{refId} [delete]
func DeleteWishlistImage(w http.ResponseWriter, r *http.Request) {
	userID, id, ok := wishlistOwner(w, r)
	if !ok {
		return
	}
	t, ok := imageTarget(w, r, id)
	if !ok {
		return
	}
	if err := wishlists.DeleteImage(userID, t); err != nil {
		wishlistError(w, r, err, "DeleteWishlistImage")
		return
	}
	renderWishlistDetail(w, r, userID, id, "DeleteWishlistImage.Get")
}

// ── Link preview ─────────────────────────────────────────────────────────────

// WishlistLinkPreviewInput is the URL to preview.
type WishlistLinkPreviewInput struct {
	URL string `json:"url"`
}

// WishlistLinkPreview is what was found on the page; PreviewImageID can be
// passed back in an item payload to adopt the page's image.
type WishlistLinkPreview struct {
	linkpreview.Result
	PreviewImageID string `json:"previewImageId,omitempty"`
}

// PreviewWishlistLink godoc
//
//	@ID				PreviewWishlistLink
//	@Summary		Fetch a product page to prefill a wishlist item
//	@Description	Fetches the page server-side (public addresses only) and returns its title, site, price and a stored copy of its image.
//	@Tags			Wishlists
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			body	body		handlers.WishlistLinkPreviewInput	true	"url"
//	@Success		200		{object}	handlers.WishlistLinkPreview
//	@Failure		400		{object}	render.ErrorResponse	"Invalid URL"
//	@Failure		422		{object}	render.ErrorResponse	"Page could not be fetched"
//	@Router			/api/v1/user/wishlists/link-preview [post]
func PreviewWishlistLink(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var in WishlistLinkPreviewInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	res, err := linkFetcher.Fetch(r.Context(), in.URL)
	if err != nil {
		if errors.Is(err, linkpreview.ErrInvalidURL) {
			render.BadRequest(w, r, err)
			return
		}
		zap.L().Info("wishlists: link preview failed", zap.Error(err))
		render.UnprocessableEntity(w, r, linkpreview.ErrFetch)
		return
	}
	out := WishlistLinkPreview{Result: res}
	if res.ImageURL != "" {
		if data, err := linkFetcher.FetchImage(r.Context(), res.ImageURL); err == nil {
			if id, err := wishlists.StorePreviewImage(userID, bytes.NewReader(data)); err == nil {
				out.PreviewImageID = id
			}
		}
	}
	ensureFavicon(res.URL, res.IconURL)
	render.JSON(w, r, out)
}

// ensureFavicon stores the favicon of link's site once per domain (best
// effort). iconURL is the icon the page declares, when known.
func ensureFavicon(link, iconURL string) {
	domain := wishlists.LinkDomain(link)
	if link == "" || !wishlists.ValidDomain(domain) || wishlists.HasFavicon(domain) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	candidates := []string{iconURL}
	if u, err := linkpreview.ValidateURL(link); err == nil {
		candidates = append(candidates, u.Scheme+"://"+u.Host+"/favicon.ico")
		if iconURL == "" {
			// Not known yet: the page may declare a non-default icon.
			if res, err := linkFetcher.Fetch(ctx, link); err == nil {
				candidates = append(candidates, res.IconURL)
			}
		}
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if data, err := linkFetcher.FetchImage(ctx, c); err == nil && wishlists.StoreFavicon(domain, data) == nil {
			return
		}
	}
}

// GetLinkFavicon godoc
//
//	@ID				GetLinkFavicon
//	@Summary		Favicon of a site linked from a wishlist
//	@Description	No authentication. Only serves icons already stored by a link preview; 404 otherwise.
//	@Tags			Public wishlists
//	@Produce		image/png
//	@Param			domain	path	string	true	"site domain, e.g. amazon.fr"
//	@Success		200
//	@Failure		404	{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/public/favicons/{domain} [get]
func GetLinkFavicon(w http.ResponseWriter, r *http.Request) {
	data, mt, err := wishlists.OpenFavicon(chi.URLParam(r, "domain"))
	if err != nil {
		render.NotFound(w, r, err)
		return
	}
	w.Header().Set("Content-Type", mt)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	_, _ = w.Write(data)
}

// ── Public (share link, no auth) ─────────────────────────────────────────────

// GetPublicWishlist godoc
//
//	@ID				GetPublicWishlist
//	@Summary		View a public wishlist through its share link
//	@Description	No authentication. 404 when the link is unknown or the wishlist is private. Items say how much is reserved, never by whom.
//	@Tags			Public wishlists
//	@Produce		json
//	@Param			token	path		string	true	"share token"
//	@Success		200		{object}	wishlists.PublicWishlist
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/public/wishlists/{token} [get]
func GetPublicWishlist(w http.ResponseWriter, r *http.Request) {
	out, found, err := wishlists.R().GetPublic(chi.URLParam(r, "token"))
	if err != nil {
		render.Error(w, r, err, "GetPublicWishlist")
		return
	}
	if !found {
		render.NotFound(w, r, wishlists.ErrNotFound)
		return
	}
	render.JSON(w, r, out)
}

// GetPublicWishlistImage godoc
//
//	@ID				GetPublicWishlistImage
//	@Summary		Download an image of a public wishlist
//	@Tags			Public wishlists
//	@Produce		octet-stream
//	@Param			token	path	string	true	"share token"
//	@Param			kind	path	string	true	"cover, section or item"	Enums(cover, section, item)
//	@Param			refId	path	string	true	"wishlist (any id for the cover), section or item id"
//	@Success		200		{file}	binary	"image"
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/public/wishlists/{token}/images/{kind}/{refId} [get]
func GetPublicWishlistImage(w http.ResponseWriter, r *http.Request) {
	kind := wishlists.ImageKind(chi.URLParam(r, "kind"))
	refID, ok := ParseParamUUID(w, r, "refId")
	if !ok {
		return
	}
	ref, rc, err := wishlists.OpenPublicImage(chi.URLParam(r, "token"), kind, refID)
	if err != nil {
		if errors.Is(err, wishlists.ErrImageNotFound) {
			render.NotFound(w, r, err)
			return
		}
		render.Error(w, r, err, "GetPublicWishlistImage")
		return
	}
	streamWishlistImage(w, r, ref, rc)
}

// ReserveWishlistItem godoc
//
//	@ID				ReserveWishlistItem
//	@Summary		Reserve (part of) an item of a public wishlist
//	@Description	No authentication. Keep the returned release token to cancel the reservation.
//	@Tags			Public wishlists
//	@Accept			json
//	@Produce		json
//	@Param			token	path		string					true	"share token"
//	@Param			itemId	path		string					true	"item id"
//	@Param			body	body		wishlists.ReserveInput	false	"name, quantity, message"
//	@Success		200		{object}	wishlists.Reservation
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Failure		409		{object}	render.ErrorResponse	"Not reservable"
//	@Router			/api/v1/public/wishlists/{token}/items/{itemId}/reserve [post]
func ReserveWishlistItem(w http.ResponseWriter, r *http.Request) {
	itemID, ok := ParseParamUUID(w, r, "itemId")
	if !ok {
		return
	}
	var in wishlists.ReserveInput
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			render.BadRequest(w, r, errors.New("invalid body"))
			return
		}
	}
	in.Normalize()
	if ok, err := in.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return
	}
	release, err := wishlists.R().Reserve(chi.URLParam(r, "token"), itemID, in)
	if err != nil {
		wishlistError(w, r, err, "ReserveWishlistItem")
		return
	}
	render.JSON(w, r, wishlists.Reservation{ItemID: itemID, Quantity: in.Quantity, ReleaseToken: release})
}

// ReleaseWishlistItem godoc
//
//	@ID				ReleaseWishlistItem
//	@Summary		Cancel a reservation on a public wishlist
//	@Tags			Public wishlists
//	@Accept			json
//	@Param			token	path	string					true	"share token"
//	@Param			itemId	path	string					true	"item id"
//	@Param			body	body	wishlists.ReleaseInput	true	"release token"
//	@Success		204
//	@Failure		404	{object}	render.ErrorResponse	"Not Found"
//	@Router			/api/v1/public/wishlists/{token}/items/{itemId}/reserve [delete]
func ReleaseWishlistItem(w http.ResponseWriter, r *http.Request) {
	itemID, ok := ParseParamUUID(w, r, "itemId")
	if !ok {
		return
	}
	var in wishlists.ReleaseInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.ReleaseToken == "" {
		render.BadRequest(w, r, errors.New("invalid body"))
		return
	}
	if err := wishlists.R().Release(chi.URLParam(r, "token"), itemID, in.ReleaseToken); err != nil {
		wishlistError(w, r, err, "ReleaseWishlistItem")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
