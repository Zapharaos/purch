package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/wishlists"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// wishlistError maps wishlist domain errors to HTTP responses.
func wishlistError(w http.ResponseWriter, r *http.Request, err error, op string) {
	switch {
	case errors.Is(err, wishlists.ErrNotFound), errors.Is(err, wishlists.ErrItemNotFound),
		errors.Is(err, wishlists.ErrNotReserved):
		render.NotFound(w, r, err)
	case errors.Is(err, wishlists.ErrAlreadyReserved), errors.Is(err, wishlists.ErrItemNotReservable):
		render.Conflict(w, r, err)
	case errors.Is(err, wishlists.ErrItemOrder):
		render.BadRequest(w, r, err)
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

func decodeWishlistInput(w http.ResponseWriter, r *http.Request) (wishlists.Input, bool) {
	var in wishlists.Input
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return in, false
	}
	in.Normalize()
	if ok, err := in.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return in, false
	}
	return in, true
}

func decodeWishlistItemInput(w http.ResponseWriter, r *http.Request) (wishlists.ItemInput, bool) {
	var in wishlists.ItemInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		render.BadRequest(w, r, errors.New("invalid body"))
		return in, false
	}
	in.Normalize()
	if ok, err := in.IsValid(); !ok {
		render.BadRequest(w, r, err)
		return in, false
	}
	return in, true
}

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
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/wishlists [post]
func CreateWishlist(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	in, ok := decodeWishlistInput(w, r)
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
//	@Summary		Get a wishlist with its items
//	@Description	Owner view: reservations made by visitors are never included.
//	@Tags			Wishlists
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"wishlist id"
//	@Success		200	{object}	wishlists.Detail
//	@Failure		401	{string}	string					"Unauthorized"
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
//	@Summary		Update a wishlist (name, description, visibility)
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
	in, ok := decodeWishlistInput(w, r)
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
	if err := wishlists.R().Delete(userID, id); err != nil {
		wishlistError(w, r, err, "DeleteWishlist")
		return
	}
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
	in, ok := decodeWishlistItemInput(w, r)
	if !ok {
		return
	}
	if _, err := wishlists.R().CreateItem(userID, id, in); err != nil {
		wishlistError(w, r, err, "CreateWishlistItem")
		return
	}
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
	in, ok := decodeWishlistItemInput(w, r)
	if !ok {
		return
	}
	if err := wishlists.R().UpdateItem(userID, id, itemID, in); err != nil {
		wishlistError(w, r, err, "UpdateWishlistItem")
		return
	}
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
	if err := wishlists.R().DeleteItem(userID, id, itemID); err != nil {
		wishlistError(w, r, err, "DeleteWishlistItem")
		return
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
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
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

// ── Public (share link, no auth) ─────────────────────────────────────────────

// GetPublicWishlist godoc
//
//	@ID				GetPublicWishlist
//	@Summary		View a public wishlist through its share link
//	@Description	No authentication. 404 when the link is unknown or the wishlist is private. Items say whether they are reserved, never by whom.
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

// ReserveWishlistItem godoc
//
//	@ID				ReserveWishlistItem
//	@Summary		Reserve an item of a public wishlist
//	@Description	No authentication. Keep the returned release token to cancel the reservation.
//	@Tags			Public wishlists
//	@Accept			json
//	@Produce		json
//	@Param			token	path		string					true	"share token"
//	@Param			itemId	path		string					true	"item id"
//	@Param			body	body		wishlists.ReserveInput	false	"optional name"
//	@Success		200		{object}	wishlists.Reservation
//	@Failure		404		{object}	render.ErrorResponse	"Not Found"
//	@Failure		409		{object}	render.ErrorResponse	"Already reserved or purchased"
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
	in.Name = strings.TrimSpace(in.Name)
	if len([]rune(in.Name)) > wishlists.MaxReserverLength {
		render.BadRequest(w, r, wishlists.ErrReserverTooLong)
		return
	}
	release, err := wishlists.R().Reserve(chi.URLParam(r, "token"), itemID, in.Name)
	if err != nil {
		wishlistError(w, r, err, "ReserveWishlistItem")
		return
	}
	render.JSON(w, r, wishlists.Reservation{ItemID: itemID, ReleaseToken: release})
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
