package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Zapharaos/purch-backend/internal/wishlists"
	"github.com/google/uuid"
)

// Wishlists: named lists of wished items, which the user may share with a link. Two things
// stay in the app: sharing a list, which makes it public, and the reservations left by the
// visitors, which are meant to be a surprise.

type wishlistItemDTO struct {
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	Section    string   `json:"section,omitempty"`
	Link       string   `json:"link,omitempty"`
	Note       string   `json:"note,omitempty"`
	PriceCents *int64   `json:"priceCents,omitempty"`
	Currency   string   `json:"currency"`
	Priority   int      `json:"priority"`
	Quantity   int      `json:"quantity"`
	GroupGift  bool     `json:"groupGift,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Purchased  bool     `json:"purchased"`
	PurchaseID string   `json:"purchaseId,omitempty"`
}

type wishlistDTO struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Visibility  string            `json:"visibility"`
	Currency    string            `json:"currency"`
	BudgetCents *int64            `json:"budgetCents,omitempty"`
	EventDate   string            `json:"eventDate,omitempty"`
	Archived    bool              `json:"archived"`
	ItemCount   int               `json:"itemCount"`
	Sections    []string          `json:"sections,omitempty"`
	Items       []wishlistItemDTO `json:"items,omitempty"`
}

func toWishlistDTO(w wishlists.Wishlist) wishlistDTO {
	return wishlistDTO{
		ID: w.ID.String(), Name: w.Name, Description: w.Description, Visibility: w.Visibility, Currency: w.Currency,
		BudgetCents: w.BudgetCents, EventDate: fmtDate(w.EventDate), Archived: w.ArchivedAt != nil, ItemCount: w.ItemCount,
	}
}

func toWishlistDetailDTO(d wishlists.Detail) wishlistDTO {
	out := toWishlistDTO(d.Wishlist)
	sections := map[uuid.UUID]string{}
	for _, s := range d.Sections {
		sections[s.ID] = s.Title
		out.Sections = append(out.Sections, s.Title)
	}
	for _, it := range d.Items {
		dto := wishlistItemDTO{
			ID: it.ID.String(), Label: it.Label, Link: it.Link, Note: it.Note, PriceCents: it.PriceCents, Currency: it.Currency,
			Priority: it.Priority, Quantity: it.Quantity, GroupGift: it.GroupGift, Tags: it.Tags, Purchased: it.PurchasedAt != nil,
		}
		if it.SectionID != nil {
			dto.Section = sections[*it.SectionID]
		}
		if it.PurchaseID != nil {
			dto.PurchaseID = it.PurchaseID.String()
		}
		out.Items = append(out.Items, dto)
	}
	return out
}

// --- inputs / outputs --------------------------------------------------------

type wishlistRefInput struct {
	Wishlist string `json:"wishlist" jsonschema:"The wishlist name (case-insensitive) or id"`
}

type wishlistCreateInput struct {
	Name        string `json:"name" jsonschema:"Wishlist name, e.g. 'Christmas'"`
	Description string `json:"description,omitempty" jsonschema:"Optional description"`
	Currency    string `json:"currency,omitempty" jsonschema:"ISO 4217 currency of the budget (default EUR)"`
	BudgetCents *int64 `json:"budgetCents,omitempty" jsonschema:"Optional budget, in cents"`
	EventDate   string `json:"eventDate,omitempty" jsonschema:"Optional date of the event, YYYY-MM-DD. The list ends one week after it"`
}

type wishlistUpdateInput struct {
	Wishlist    string  `json:"wishlist" jsonschema:"The wishlist name (case-insensitive) or id"`
	Name        *string `json:"name,omitempty" jsonschema:"New name"`
	Description *string `json:"description,omitempty" jsonschema:"New description"`
	Currency    *string `json:"currency,omitempty" jsonschema:"ISO 4217 currency of the budget"`
	BudgetCents *int64  `json:"budgetCents,omitempty" jsonschema:"New budget, in cents; 0 removes it"`
	EventDate   *string `json:"eventDate,omitempty" jsonschema:"New date of the event, YYYY-MM-DD; empty string removes it"`
	Archived    *bool   `json:"archived,omitempty" jsonschema:"true archives the wishlist, false restores it"`
}

type wishlistItemAddInput struct {
	Wishlist   string   `json:"wishlist" jsonschema:"The wishlist name (case-insensitive) or id"`
	Label      string   `json:"label" jsonschema:"What is wished"`
	Section    string   `json:"section,omitempty" jsonschema:"Section title (created if new); omit for no section"`
	Link       string   `json:"link,omitempty" jsonschema:"Address of the product page, http or https"`
	Note       string   `json:"note,omitempty" jsonschema:"Optional note, e.g. a size or a color"`
	PriceCents *int64   `json:"priceCents,omitempty" jsonschema:"Price of one unit, in cents"`
	Currency   string   `json:"currency,omitempty" jsonschema:"ISO 4217 currency of the price (default EUR)"`
	Priority   *int     `json:"priority,omitempty" jsonschema:"0 low, 1 normal (default), 2 high"`
	Quantity   int      `json:"quantity,omitempty" jsonschema:"Number of units wished (default 1)"`
	Tags       []string `json:"tags,omitempty" jsonschema:"Tags of the item, private to the wishlist"`
}

type wishlistItemUpdateInput struct {
	Wishlist   string    `json:"wishlist" jsonschema:"The wishlist name (case-insensitive) or id"`
	ItemID     string    `json:"itemId" jsonschema:"The item id (from wishlist_get)"`
	Label      *string   `json:"label,omitempty" jsonschema:"What is wished"`
	Section    *string   `json:"section,omitempty" jsonschema:"Section title (created if new); empty string = no section"`
	Link       *string   `json:"link,omitempty" jsonschema:"Address of the product page; empty string removes it"`
	Note       *string   `json:"note,omitempty" jsonschema:"New note"`
	PriceCents *int64    `json:"priceCents,omitempty" jsonschema:"Price of one unit, in cents"`
	Currency   *string   `json:"currency,omitempty" jsonschema:"ISO 4217 currency of the price"`
	Priority   *int      `json:"priority,omitempty" jsonschema:"0 low, 1 normal, 2 high"`
	Quantity   *int      `json:"quantity,omitempty" jsonschema:"Number of units wished"`
	Tags       *[]string `json:"tags,omitempty" jsonschema:"Replaces every tag of the item"`
	Purchased  *bool     `json:"purchased,omitempty" jsonschema:"Mark the item as bought or not, without recording a purchase"`
}

type wishlistItemInput struct {
	Wishlist string `json:"wishlist" jsonschema:"The wishlist name (case-insensitive) or id"`
	ItemID   string `json:"itemId" jsonschema:"The item id (from wishlist_get)"`
}

type wishlistListOutput struct {
	Wishlists []wishlistDTO `json:"wishlists"`
}

type wishlistOutput struct {
	Wishlist wishlistDTO `json:"wishlist"`
}

type wishlistItemOutput struct {
	Item wishlistItemDTO `json:"item"`
}

// --- tools -------------------------------------------------------------------

func toolWishlistList(ctx context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, wishlistListOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, wishlistListOutput{}, errUnauthenticated
	}
	list, err := wishlists.R().List(user.ID)
	if err != nil {
		return nil, wishlistListOutput{}, toolErr(err, "wishlist_list")
	}
	out := wishlistListOutput{Wishlists: make([]wishlistDTO, 0, len(list))}
	for _, w := range list {
		out.Wishlists = append(out.Wishlists, toWishlistDTO(w))
	}
	return nil, out, nil
}

func toolWishlistGet(ctx context.Context, _ *mcpsdk.CallToolRequest, in wishlistRefInput) (*mcpsdk.CallToolResult, wishlistOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, wishlistOutput{}, errUnauthenticated
	}
	w, err := resolveWishlist(user.ID, in.Wishlist)
	if err != nil {
		return nil, wishlistOutput{}, err
	}
	return wishlistDetailOutput(user.ID, w.ID)
}

func toolWishlistCreate(ctx context.Context, _ *mcpsdk.CallToolRequest, in wishlistCreateInput) (*mcpsdk.CallToolResult, wishlistOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, wishlistOutput{}, errUnauthenticated
	}
	input := wishlists.Input{Name: in.Name, Description: in.Description, Currency: in.Currency, BudgetCents: in.BudgetCents}
	var err error
	if input.EventDate, err = parseDate(in.EventDate); err != nil {
		return nil, wishlistOutput{}, err
	}
	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		return nil, wishlistOutput{}, err
	}
	id, err := wishlists.R().Create(user.ID, input)
	if err != nil {
		return nil, wishlistOutput{}, toolErr(err, "wishlist_create")
	}
	return wishlistDetailOutput(user.ID, id)
}

func toolWishlistUpdate(ctx context.Context, _ *mcpsdk.CallToolRequest, in wishlistUpdateInput) (*mcpsdk.CallToolResult, wishlistOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, wishlistOutput{}, errUnauthenticated
	}
	w, err := resolveWishlist(user.ID, in.Wishlist)
	if err != nil {
		return nil, wishlistOutput{}, err
	}
	input := wishlists.Input{
		Name: w.Name, Description: w.Description, Visibility: w.Visibility, ThemeColor: w.ThemeColor, BudgetCents: w.BudgetCents,
		Currency: w.Currency, EventDate: w.EventDate, Archived: w.ArchivedAt != nil, ShowReservations: w.ShowReservations,
	}
	set(&input.Name, in.Name)
	set(&input.Description, in.Description)
	set(&input.Currency, in.Currency)
	set(&input.Archived, in.Archived)
	setBudget(&input.BudgetCents, in.BudgetCents)
	if err := setDate(&input.EventDate, in.EventDate); err != nil {
		return nil, wishlistOutput{}, err
	}
	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		return nil, wishlistOutput{}, err
	}
	if err := wishlists.R().Update(user.ID, w.ID, input); err != nil {
		return nil, wishlistOutput{}, toolErr(err, "wishlist_update")
	}
	return wishlistDetailOutput(user.ID, w.ID)
}

func toolWishlistDelete(ctx context.Context, _ *mcpsdk.CallToolRequest, in wishlistRefInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, deleteOutput{}, errUnauthenticated
	}
	w, err := resolveWishlist(user.ID, in.Wishlist)
	if err != nil {
		return nil, deleteOutput{}, err
	}
	images, err := wishlists.R().Delete(user.ID, w.ID)
	if err != nil {
		return nil, deleteOutput{}, toolErr(err, "wishlist_delete")
	}
	wishlists.CleanupBlobs(images...)
	return nil, deleteOutput{Deleted: true}, nil
}

func toolWishlistItemAdd(ctx context.Context, _ *mcpsdk.CallToolRequest, in wishlistItemAddInput) (*mcpsdk.CallToolResult, wishlistItemOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, wishlistItemOutput{}, errUnauthenticated
	}
	w, err := resolveWishlist(user.ID, in.Wishlist)
	if err != nil {
		return nil, wishlistItemOutput{}, err
	}
	input := wishlists.ItemInput{
		Label: in.Label, Link: in.Link, Note: in.Note, PriceCents: in.PriceCents, Currency: in.Currency,
		Priority: in.Priority, Quantity: in.Quantity, Tags: in.Tags,
	}
	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		return nil, wishlistItemOutput{}, err
	}
	if input.SectionID, err = resolveCreateWishlistSection(user.ID, w.ID, in.Section); err != nil {
		return nil, wishlistItemOutput{}, err
	}
	id, err := wishlists.R().CreateItem(user.ID, w.ID, input)
	if err != nil {
		return nil, wishlistItemOutput{}, toolErr(err, "wishlist_item_add")
	}
	return wishlistItemOutputFor(user.ID, w.ID, id)
}

func toolWishlistItemUpdate(ctx context.Context, _ *mcpsdk.CallToolRequest, in wishlistItemUpdateInput) (*mcpsdk.CallToolResult, wishlistItemOutput, error) {
	userID, wishlistID, itemID, err := resolveWishlistItem(ctx, in.Wishlist, in.ItemID)
	if err != nil {
		return nil, wishlistItemOutput{}, err
	}
	it, found, err := wishlists.R().GetItem(userID, wishlistID, itemID)
	if err != nil {
		return nil, wishlistItemOutput{}, toolErr(err, "wishlist_item_update")
	}
	if !found {
		return nil, wishlistItemOutput{}, errWishlistItemNotFound
	}
	input := wishlists.ItemInput{
		SectionID: it.SectionID, Label: it.Label, Link: it.Link, LinkTitle: it.LinkTitle, LinkSite: it.LinkSite, Note: it.Note,
		PriceCents: it.PriceCents, Currency: it.Currency, Priority: &it.Priority, Quantity: it.Quantity, GroupGift: it.GroupGift,
		Tags: it.Tags, Purchased: it.PurchasedAt != nil,
	}
	if in.Link != nil && strings.TrimSpace(*in.Link) != it.Link {
		input.Link, input.LinkTitle, input.LinkSite = *in.Link, "", ""
	}
	set(&input.Label, in.Label)
	set(&input.Note, in.Note)
	set(&input.Currency, in.Currency)
	set(input.Priority, in.Priority)
	set(&input.Quantity, in.Quantity)
	set(&input.Tags, in.Tags)
	set(&input.Purchased, in.Purchased)
	if in.PriceCents != nil {
		input.PriceCents = in.PriceCents
	}
	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		return nil, wishlistItemOutput{}, err
	}
	if in.Section != nil {
		if input.SectionID, err = resolveCreateWishlistSection(userID, wishlistID, *in.Section); err != nil {
			return nil, wishlistItemOutput{}, err
		}
	}
	if err := wishlists.R().UpdateItem(userID, wishlistID, itemID, input); err != nil {
		return nil, wishlistItemOutput{}, toolErr(err, "wishlist_item_update")
	}
	return wishlistItemOutputFor(userID, wishlistID, itemID)
}

func toolWishlistItemDelete(ctx context.Context, _ *mcpsdk.CallToolRequest, in wishlistItemInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
	userID, wishlistID, itemID, err := resolveWishlistItem(ctx, in.Wishlist, in.ItemID)
	if err != nil {
		return nil, deleteOutput{}, err
	}
	image, err := wishlists.R().DeleteItem(userID, wishlistID, itemID)
	if err != nil {
		return nil, deleteOutput{}, toolErr(err, "wishlist_item_delete")
	}
	if image != nil {
		wishlists.CleanupBlobs(*image)
	}
	return nil, deleteOutput{Deleted: true}, nil
}

func toolWishlistItemPurchase(ctx context.Context, _ *mcpsdk.CallToolRequest, in wishlistItemInput) (*mcpsdk.CallToolResult, purchaseOutput, error) {
	userID, wishlistID, itemID, err := resolveWishlistItem(ctx, in.Wishlist, in.ItemID)
	if err != nil {
		return nil, purchaseOutput{}, err
	}
	id, err := wishlists.PurchaseItem(userID, wishlistID, itemID)
	if err != nil {
		return nil, purchaseOutput{}, toolErr(err, "wishlist_item_purchase")
	}
	return toolPurchaseGet(ctx, nil, purchaseIDInput{ID: id.String()})
}

// --- helpers -----------------------------------------------------------------

var errWishlistItemNotFound = errors.New("wishlist item not found")

func wishlistDetailOutput(userID, id uuid.UUID) (*mcpsdk.CallToolResult, wishlistOutput, error) {
	d, found, err := wishlists.LoadDetail(userID, id)
	if err != nil {
		return nil, wishlistOutput{}, toolErr(err, "wishlist_get")
	}
	if !found {
		return nil, wishlistOutput{}, errors.New("wishlist not found")
	}
	return nil, wishlistOutput{Wishlist: toWishlistDetailDTO(d)}, nil
}

func wishlistItemOutputFor(userID, wishlistID, itemID uuid.UUID) (*mcpsdk.CallToolResult, wishlistItemOutput, error) {
	_, out, err := wishlistDetailOutput(userID, wishlistID)
	if err != nil {
		return nil, wishlistItemOutput{}, err
	}
	i := slices.IndexFunc(out.Wishlist.Items, func(it wishlistItemDTO) bool { return it.ID == itemID.String() })
	if i < 0 {
		return nil, wishlistItemOutput{}, errWishlistItemNotFound
	}
	return nil, wishlistItemOutput{Item: out.Wishlist.Items[i]}, nil
}

// resolveWishlist finds one of the user's wishlists by id or name (case-insensitive). Two
// lists may have the same name: the id is then required.
func resolveWishlist(userID uuid.UUID, ref string) (wishlists.Wishlist, error) {
	list, err := wishlists.R().List(userID)
	if err != nil {
		return wishlists.Wishlist{}, toolErr(err, "resolve_wishlist")
	}
	i, err := findByRef("wishlist", ref, len(list), func(i int) (uuid.UUID, string) { return list[i].ID, list[i].Name })
	if err != nil {
		return wishlists.Wishlist{}, err
	}
	return list[i], nil
}

// findByRef returns the index of the one element whose id or name (case-insensitive) is ref.
func findByRef(kind, ref string, n int, at func(int) (uuid.UUID, string)) (int, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return 0, fmt.Errorf("%s is required", kind)
	}
	found := -1
	for i := range n {
		id, name := at(i)
		if strings.EqualFold(id.String(), ref) {
			return i, nil
		}
		if strings.EqualFold(name, ref) {
			if found >= 0 {
				return 0, fmt.Errorf("several %ss are named %q: pass the id", kind, ref)
			}
			found = i
		}
	}
	if found < 0 {
		return 0, fmt.Errorf("%s %q not found", kind, ref)
	}
	return found, nil
}

func resolveWishlistItem(ctx context.Context, wishlist, item string) (userID, wishlistID, itemID uuid.UUID, err error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return userID, wishlistID, itemID, errUnauthenticated
	}
	w, err := resolveWishlist(user.ID, wishlist)
	if err != nil {
		return userID, wishlistID, itemID, err
	}
	if itemID, err = uuid.Parse(item); err != nil {
		return userID, wishlistID, itemID, fmt.Errorf("invalid itemId %q", item)
	}
	return user.ID, w.ID, itemID, nil
}

// resolveCreateWishlistSection finds a section of the wishlist by title, creating it when new;
// nil for an empty title.
func resolveCreateWishlistSection(userID, wishlistID uuid.UUID, title string) (*uuid.UUID, error) {
	in := wishlists.SectionInput{Title: title}
	in.Normalize()
	if in.Title == "" {
		return nil, nil
	}
	sections, err := wishlists.R().ListSections(userID, wishlistID)
	if err != nil {
		return nil, toolErr(err, "wishlist_sections")
	}
	for _, s := range sections {
		if strings.EqualFold(s.Title, in.Title) {
			return &s.ID, nil
		}
	}
	if ok, err := in.IsValid(); !ok {
		return nil, err
	}
	id, err := wishlists.R().CreateSection(userID, wishlistID, in)
	if err != nil {
		return nil, toolErr(err, "wishlist_sections")
	}
	return &id, nil
}
