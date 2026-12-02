package wishlists

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

var (
	// ErrStorageUnavailable is returned when the storage backend is not configured.
	ErrStorageUnavailable = errors.New("storage-unavailable")
	// ErrImageNotFound is returned when the slot has no image.
	ErrImageNotFound = errors.New("wishlist-image-not-found")
	// ErrImageTooLarge is returned when the uploaded file exceeds the size limit.
	ErrImageTooLarge = errors.New("wishlist-image-too-large")
	// ErrImageType is returned when the uploaded bytes are not an accepted image.
	ErrImageType = errors.New("wishlist-image-type-not-allowed")
)

// defaultMaxImageMB caps an uploaded image when storage.max_avatar_mb is unset.
const defaultMaxImageMB = 5

// allowedMIMEs maps the accepted (sniffed) image types to their file extension.
var allowedMIMEs = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

// previewIDRe matches the id handed out for a link-preview image: <uuid><ext>.
var previewIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.(jpg|png|webp|gif)$`)

// MaxImageBytes returns the per-image upload limit in bytes.
func MaxImageBytes() int64 {
	mb := viper.GetInt64("storage.max_avatar_mb")
	if mb <= 0 {
		mb = defaultMaxImageMB
	}
	return mb << 20
}

// ── Detail ───────────────────────────────────────────────────────────────────

// LoadDetail returns the owner's view of a wishlist with its sections and
// items; contributions are included only when the surprise mode is off.
func LoadDetail(userID, id uuid.UUID) (Detail, bool, error) {
	w, found, err := R().Get(userID, id)
	if err != nil || !found {
		return Detail{}, found, err
	}
	sections, err := R().ListSections(userID, id)
	if err != nil {
		return Detail{}, false, err
	}
	items, err := R().ListItems(userID, id)
	if err != nil {
		return Detail{}, false, err
	}
	byItem := map[uuid.UUID][]Contribution{}
	if w.ShowReservations {
		contributions, err := R().ListContributions(userID, id)
		if err != nil {
			return Detail{}, false, err
		}
		for _, c := range contributions {
			byItem[c.ItemID] = append(byItem[c.ItemID], c)
		}
	}
	out := Detail{Wishlist: w, Sections: sections, Items: make([]OwnerItem, len(items))}
	all := make([][]string, len(items))
	for i, it := range items {
		out.Items[i] = OwnerItem{Item: it, Contributions: byItem[it.ID]}
		all[i] = it.Tags
	}
	out.Tags = collectTags(all)
	return out, true, nil
}

// collectTags returns the sorted union of tag lists.
func collectTags(lists [][]string) []string {
	out := []string{}
	for _, l := range lists {
		for _, t := range l {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	slices.Sort(out)
	return out
}

func publicItemsTags(items []PublicItem) [][]string {
	out := make([][]string, len(items))
	for i, it := range items {
		out[i] = it.Tags
	}
	return out
}

// ── Images ───────────────────────────────────────────────────────────────────

// readImage reads src under the size cap and sniffs its type.
func readImage(src io.Reader) ([]byte, string, string, error) {
	max := MaxImageBytes()
	data, err := io.ReadAll(io.LimitReader(src, max+1))
	if err != nil {
		return nil, "", "", err
	}
	if int64(len(data)) > max {
		return nil, "", "", ErrImageTooLarge
	}
	// Server-side MIME sniffing: the client-supplied type is never trusted.
	mimeType := http.DetectContentType(data)
	ext, ok := allowedMIMEs[mimeType]
	if !ok {
		return nil, "", "", ErrImageType
	}
	return data, mimeType, ext, nil
}

func imageKey(wishlistID uuid.UUID, ext string) string {
	return "wishlists/" + wishlistID.String() + "/" + uuid.New().String() + ext
}

// UploadImage validates the bytes, stores them and attaches them to the target,
// removing the image it replaces.
func UploadImage(userID uuid.UUID, t ImageTarget, src io.Reader) error {
	if storage.R() == nil {
		return ErrStorageUnavailable
	}
	data, mimeType, ext, err := readImage(src)
	if err != nil {
		return err
	}
	return attach(userID, t, data, mimeType, ext)
}

func attach(userID uuid.UUID, t ImageTarget, data []byte, mimeType, ext string) error {
	key := imageKey(t.WishlistID, ext)
	if _, err := storage.R().Save(key, bytes.NewReader(data)); err != nil {
		return err
	}
	prev, err := R().SetImage(userID, t, ImageRef{Key: key, Mime: mimeType})
	if err != nil {
		CleanupBlobs(key)
		return err
	}
	if prev != nil && *prev != key {
		CleanupBlobs(*prev)
	}
	return nil
}

// DeleteImage removes the target's image (idempotent).
func DeleteImage(userID uuid.UUID, t ImageTarget) error {
	prev, err := R().ClearImage(userID, t)
	if err != nil {
		return err
	}
	if prev != nil {
		CleanupBlobs(*prev)
	}
	return nil
}

// OpenImage returns the owner's image of the target. The caller closes it.
func OpenImage(userID uuid.UUID, t ImageTarget) (ImageRef, io.ReadCloser, error) {
	ref, found, err := R().Image(userID, t)
	if err != nil {
		return ImageRef{}, nil, err
	}
	if !found {
		return ImageRef{}, nil, ErrImageNotFound
	}
	return openRef(ref)
}

// OpenPublicImage returns an image of a public wishlist. The caller closes it.
func OpenPublicImage(token string, kind ImageKind, refID uuid.UUID) (ImageRef, io.ReadCloser, error) {
	ref, found, err := R().PublicImage(token, kind, refID)
	if err != nil {
		return ImageRef{}, nil, err
	}
	if !found {
		return ImageRef{}, nil, ErrImageNotFound
	}
	return openRef(ref)
}

func openRef(ref ImageRef) (ImageRef, io.ReadCloser, error) {
	if storage.R() == nil {
		return ImageRef{}, nil, ErrStorageUnavailable
	}
	rc, err := storage.R().Open(ref.Key)
	if err != nil {
		return ImageRef{}, nil, err
	}
	return ref, rc, nil
}

// CleanupBlobs best-effort removes stored blobs.
func CleanupBlobs(keys ...string) {
	if storage.R() == nil {
		return
	}
	for _, key := range keys {
		if err := storage.R().Delete(key); err != nil {
			zap.L().Warn("wishlists: failed to clean up image blob", zap.String("key", key), zap.Error(err))
		}
	}
}

func previewKey(userID uuid.UUID, id string) string {
	return "wishlists/tmp/" + userID.String() + "/" + id
}

// StorePreviewImage keeps an image fetched by a link preview until the item is
// saved, and returns its id (see ItemInput.PreviewImageID).
func StorePreviewImage(userID uuid.UUID, src io.Reader) (string, error) {
	if storage.R() == nil {
		return "", ErrStorageUnavailable
	}
	data, _, ext, err := readImage(src)
	if err != nil {
		return "", err
	}
	id := uuid.New().String() + ext
	if _, err := storage.R().Save(previewKey(userID, id), bytes.NewReader(data)); err != nil {
		return "", err
	}
	return id, nil
}

// AdoptPreviewImage makes a stored preview image the item's image.
func AdoptPreviewImage(userID, wishlistID, itemID uuid.UUID, previewID string) error {
	if !previewIDRe.MatchString(previewID) {
		return ErrPreviewImage
	}
	if storage.R() == nil {
		return ErrStorageUnavailable
	}
	tmp := previewKey(userID, previewID)
	rc, err := storage.R().Open(tmp)
	if err != nil {
		return ErrPreviewImage
	}
	data, mimeType, ext, err := readImage(rc)
	_ = rc.Close()
	if err != nil {
		return err
	}
	if path.Ext(previewID) != ext {
		return ErrPreviewImage
	}
	if err := attach(userID, ImageTarget{Kind: ImageItem, WishlistID: wishlistID, RefID: itemID}, data, mimeType, ext); err != nil {
		return err
	}
	CleanupBlobs(tmp)
	return nil
}

// ── Purchases ────────────────────────────────────────────────────────────────

// PurchaseItem records a purchase for a wishlist item (label, price, link,
// today) and marks the item as bought. Returns the new purchase id.
func PurchaseItem(userID, wishlistID, itemID uuid.UUID) (uuid.UUID, error) {
	it, found, err := R().GetItem(userID, wishlistID, itemID)
	if err != nil {
		return uuid.Nil, err
	}
	if !found {
		return uuid.Nil, ErrItemNotFound
	}
	if it.PurchaseID != nil {
		return uuid.Nil, ErrAlreadyPurchased
	}
	in := purchases.PurchaseInput{
		Label:       it.Label,
		Currency:    it.Currency,
		Link:        it.Link,
		Note:        it.Note,
		PurchasedAt: utils.Date{Time: utils.GetNowTZ()},
	}
	if it.PriceCents != nil {
		in.PriceCents = *it.PriceCents * int64(max(it.Quantity, 1))
	}
	in.Normalize()
	if ok, err := in.IsValid(); !ok {
		return uuid.Nil, err
	}
	purchaseID, err := purchases.R().Create(userID, in)
	if err != nil {
		return uuid.Nil, err
	}
	if err := R().MarkPurchased(userID, wishlistID, itemID, purchaseID); err != nil {
		return uuid.Nil, err
	}
	return purchaseID, nil
}

// ItemFromPurchase copies one of the user's purchases into a wishlist.
func ItemFromPurchase(userID, wishlistID uuid.UUID, in FromPurchaseInput) (uuid.UUID, error) {
	p, found, err := purchases.R().Get(userID, in.PurchaseID)
	if err != nil {
		return uuid.Nil, err
	}
	if !found {
		return uuid.Nil, ErrPurchaseNotFound
	}
	price := p.PriceCents
	item := ItemInput{
		SectionID:  in.SectionID,
		Label:      p.Label,
		Link:       p.Link,
		Note:       p.Note,
		PriceCents: &price,
		Currency:   p.Currency,
	}
	item.Normalize()
	if item.Label == "" {
		item.Label = "—"
	}
	if item.Link != "" && !IsHTTPURL(item.Link) {
		item.Link = ""
	}
	item.Label = truncate(item.Label, MaxLabelLength)
	item.Note = truncate(strings.TrimSpace(item.Note), MaxNoteLength)
	if ok, err := item.IsValid(); !ok {
		return uuid.Nil, err
	}
	return R().CreateItem(userID, wishlistID, item)
}
