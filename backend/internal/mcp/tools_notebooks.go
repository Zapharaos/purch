package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Zapharaos/purch-backend/internal/notebooks"
	"github.com/google/uuid"
)

// --- DTOs --------------------------------------------------------------------

type amountsDTO struct {
	Currency            string `json:"currency"`
	RetailCents         int64  `json:"retailCents"`
	PriceCents          int64  `json:"priceCents"`
	CashbackCents       int64  `json:"cashbackCents"`
	RefundedCents       int64  `json:"refundedCents"`
	ResaleProceedsCents int64  `json:"resaleProceedsCents"`
	FinalCostCents      int64  `json:"finalCostCents"`
	NetCostCents        int64  `json:"netCostCents"`
}

type totalsDTO struct {
	EntryCount int          `json:"entryCount"`
	ByCurrency []amountsDTO `json:"byCurrency"`
	Base       *amountsDTO  `json:"base,omitempty"`
}

type notebookSectionDTO struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Totals totalsDTO `json:"totals"`
}

type notebookEntryDTO struct {
	ID             string `json:"id"`
	PurchaseID     string `json:"purchaseId,omitempty"`
	SubscriptionID string `json:"subscriptionId,omitempty"`
	// Subscription is set on a subscription entry (its amounts sum the charges
	// it generated).
	Subscription *notebookSubscriptionDTO `json:"subscription,omitempty"`
	ItemID       string                   `json:"itemId,omitempty"`
	Section      string                   `json:"section,omitempty"`
	Label        string                   `json:"label"`
	Purchase     string                   `json:"purchase"`
	PurchasedAt  string                   `json:"purchasedAt,omitempty"`
	Quantity     int                      `json:"quantity"`
	Note         string                   `json:"note,omitempty"`
	Status       string                   `json:"status"`
	Amounts      amountsDTO               `json:"amounts"`
}

type notebookSubscriptionDTO struct {
	Status           string `json:"status"`
	AmountCents      int64  `json:"amountCents"`
	Currency         string `json:"currency"`
	Every            string `json:"every"`
	NextOccurrenceAt string `json:"nextOccurrenceAt,omitempty"`
	OccurrenceCount  int    `json:"occurrenceCount"`
	MonthlyCents     int64  `json:"monthlyCents"`
}

type notebookDTO struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	Description          string `json:"description,omitempty"`
	Currency             string `json:"currency"`
	BudgetCents          *int64 `json:"budgetCents,omitempty"`
	BudgetSpentCents     *int64 `json:"budgetSpentCents,omitempty"`
	BudgetRemainingCents *int64 `json:"budgetRemainingCents,omitempty"`
	Archived             bool   `json:"archived"`
	PurchaseCount        int    `json:"purchaseCount,omitempty"`
	SubscriptionCount    int    `json:"subscriptionCount,omitempty"`
	// Recurring is the running cost of the active subscriptions in use.
	Recurring   []notebooks.Recurring `json:"recurring,omitempty"`
	Sections    []notebookSectionDTO  `json:"sections"`
	Unsectioned *totalsDTO            `json:"unsectioned,omitempty"`
	Entries     []notebookEntryDTO    `json:"entries,omitempty"`
	Totals      totalsDTO             `json:"totals"`
	// Current totals the parts still in use (the current build).
	Current totalsDTO `json:"current"`
}

func toAmountsDTO(a notebooks.Amounts) amountsDTO {
	return amountsDTO(a)
}

func toTotalsDTO(t notebooks.Totals) totalsDTO {
	out := totalsDTO{EntryCount: t.EntryCount, ByCurrency: make([]amountsDTO, 0, len(t.ByCurrency))}
	for _, a := range t.ByCurrency {
		out.ByCurrency = append(out.ByCurrency, toAmountsDTO(a))
	}
	if t.Base != nil {
		b := toAmountsDTO(*t.Base)
		out.Base = &b
	}
	return out
}

func toNotebookDetailDTO(d notebooks.Detail) notebookDTO {
	sectionNames := make(map[uuid.UUID]string, len(d.Sections))
	out := notebookDTO{
		ID: d.ID.String(), Name: d.Name, Description: d.Description, Currency: d.Currency,
		BudgetCents: d.BudgetCents, BudgetSpentCents: d.BudgetSpentCents, BudgetRemainingCents: d.BudgetRemainingCents,
		Archived: d.ArchivedAt != nil, Sections: make([]notebookSectionDTO, 0, len(d.Sections)),
		Entries: make([]notebookEntryDTO, 0, len(d.Entries)), Totals: toTotalsDTO(d.Totals), Current: toTotalsDTO(d.Current),
		Recurring: d.Recurring,
	}
	for _, s := range d.Sections {
		sectionNames[s.ID] = s.Name
		out.Sections = append(out.Sections, notebookSectionDTO{ID: s.ID.String(), Name: s.Name, Totals: toTotalsDTO(s.Totals)})
	}
	unsectioned := toTotalsDTO(d.Unsectioned)
	out.Unsectioned = &unsectioned
	for _, e := range d.Entries {
		dto := notebookEntryDTO{
			ID: e.ID.String(), Label: e.Label, Purchase: e.PurchaseLabel,
			PurchasedAt: fmtDate(e.PurchasedAt), Quantity: e.Quantity, Note: e.Note, Status: e.Status, Amounts: toAmountsDTO(e.Amounts),
		}
		if e.PurchaseID != nil {
			dto.PurchaseID = e.PurchaseID.String()
		}
		if e.SubscriptionID != nil {
			dto.SubscriptionID = e.SubscriptionID.String()
		}
		if s := e.Subscription; s != nil {
			dto.Subscription = &notebookSubscriptionDTO{
				Status: s.Status, AmountCents: s.AmountCents, Currency: s.Currency,
				Every:            fmt.Sprintf("%d %s", s.IntervalCount, s.IntervalUnit),
				NextOccurrenceAt: fmtDate(s.NextOccurrenceAt), OccurrenceCount: s.OccurrenceCount, MonthlyCents: s.MonthlyCents,
			}
		}
		if e.ItemID != nil {
			dto.ItemID = e.ItemID.String()
		}
		if e.SectionID != nil {
			dto.Section = sectionNames[*e.SectionID]
		}
		out.Entries = append(out.Entries, dto)
	}
	return out
}

func toNotebookSummaryDTO(s notebooks.Summary, sections []notebooks.Section) notebookDTO {
	out := notebookDTO{
		ID: s.ID.String(), Name: s.Name, Description: s.Description, Currency: s.Currency,
		BudgetCents: s.BudgetCents, BudgetSpentCents: s.BudgetSpentCents, BudgetRemainingCents: s.BudgetRemainingCents,
		Archived: s.ArchivedAt != nil, PurchaseCount: s.PurchaseCount, SubscriptionCount: s.SubscriptionCount,
		Recurring: s.Recurring,
		Sections:  make([]notebookSectionDTO, 0, len(sections)), Totals: toTotalsDTO(s.Totals), Current: toTotalsDTO(s.Current),
	}
	for _, sec := range sections {
		out.Sections = append(out.Sections, notebookSectionDTO{ID: sec.ID.String(), Name: sec.Name})
	}
	return out
}

// --- inputs / outputs --------------------------------------------------------

type notebookListOutput struct {
	Notebooks []notebookDTO `json:"notebooks"`
}

type notebookRefInput struct {
	Notebook string `json:"notebook" jsonschema:"The notebook name (case-insensitive) or id"`
}

type notebookOutput struct {
	Notebook notebookDTO `json:"notebook"`
}

type notebookCreateInput struct {
	Name        string   `json:"name" jsonschema:"Notebook name, e.g. 'My PC build'"`
	Description string   `json:"description,omitempty" jsonschema:"Optional description"`
	Currency    string   `json:"currency,omitempty" jsonschema:"ISO 4217 currency of the budget (default EUR)"`
	BudgetCents *int64   `json:"budgetCents,omitempty" jsonschema:"Optional budget, in cents"`
	Sections    []string `json:"sections,omitempty" jsonschema:"Section names to create, in order, e.g. CPU, GPU, RAM"`
}

type notebookUpdateInput struct {
	Notebook    string  `json:"notebook" jsonschema:"The notebook name (case-insensitive) or id"`
	Name        *string `json:"name,omitempty" jsonschema:"New name"`
	Description *string `json:"description,omitempty" jsonschema:"New description"`
	Currency    *string `json:"currency,omitempty" jsonschema:"ISO 4217 currency of the budget"`
	BudgetCents *int64  `json:"budgetCents,omitempty" jsonschema:"New budget, in cents; 0 removes it"`
	Archived    *bool   `json:"archived,omitempty" jsonschema:"true archives the notebook, false restores it"`
}

type notebookAddInput struct {
	Notebook   string   `json:"notebook" jsonschema:"The notebook name (case-insensitive) or id"`
	PurchaseID string   `json:"purchaseId" jsonschema:"The purchase id (UUID)"`
	ItemIDs    []string `json:"itemIds,omitempty" jsonschema:"Item ids of the purchase to file one by one; omit to file the whole purchase"`
	Section    string   `json:"section,omitempty" jsonschema:"Section name (created in the notebook if new); omit for no section"`
	Note       string   `json:"note,omitempty" jsonschema:"Optional note on the entry"`
	Status     string   `json:"status,omitempty" jsonschema:"in_use (default, current build), replaced, sold, lost, returned or refunded"`
}

type notebookAddSubscriptionInput struct {
	Notebook       string `json:"notebook" jsonschema:"The notebook name (case-insensitive) or id"`
	SubscriptionID string `json:"subscriptionId" jsonschema:"The subscription id (UUID, from subscription_list)"`
	Section        string `json:"section,omitempty" jsonschema:"Section name (created in the notebook if new); omit for no section"`
	Note           string `json:"note,omitempty" jsonschema:"Optional note on the entry"`
	Status         string `json:"status,omitempty" jsonschema:"in_use (default, current setup), replaced, sold, lost, returned or refunded"`
}

type notebookEntryInput struct {
	Notebook string `json:"notebook" jsonschema:"The notebook name (case-insensitive) or id"`
	EntryID  string `json:"entryId" jsonschema:"The entry id (from notebook_get)"`
}

type notebookUpdateEntryInput struct {
	Notebook string  `json:"notebook" jsonschema:"The notebook name (case-insensitive) or id"`
	EntryID  string  `json:"entryId" jsonschema:"The entry id (from notebook_get)"`
	Section  *string `json:"section,omitempty" jsonschema:"Target section name (created if new); empty string = no section; omit to keep"`
	Status   string  `json:"status,omitempty" jsonschema:"in_use (current build), replaced, sold (sold or given away) lost (broken/thrown away), returned (sent back) or refunded; omit to keep"`
	Note     *string `json:"note,omitempty" jsonschema:"New note; omit to keep"`
}

// --- tools -------------------------------------------------------------------

func toolNotebookList(ctx context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, notebookListOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, notebookListOutput{}, errUnauthenticated
	}
	summaries, err := notebooks.LoadSummaries(user.ID)
	if err != nil {
		return nil, notebookListOutput{}, toolErr(err, "notebook_list")
	}
	out := notebookListOutput{Notebooks: make([]notebookDTO, 0, len(summaries))}
	for _, s := range summaries {
		sections, err := notebooks.R().ListSections(user.ID, s.ID)
		if err != nil {
			return nil, notebookListOutput{}, toolErr(err, "notebook_list")
		}
		out.Notebooks = append(out.Notebooks, toNotebookSummaryDTO(s, sections))
	}
	return nil, out, nil
}

func toolNotebookGet(ctx context.Context, _ *mcpsdk.CallToolRequest, in notebookRefInput) (*mcpsdk.CallToolResult, notebookOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, notebookOutput{}, errUnauthenticated
	}
	id, err := resolveNotebook(user.ID, in.Notebook)
	if err != nil {
		return nil, notebookOutput{}, err
	}
	return notebookDetailOutput(user.ID, id)
}

func toolNotebookCreate(ctx context.Context, _ *mcpsdk.CallToolRequest, in notebookCreateInput) (*mcpsdk.CallToolResult, notebookOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, notebookOutput{}, errUnauthenticated
	}
	input := notebooks.Input{Name: in.Name, Description: in.Description, Currency: in.Currency, BudgetCents: in.BudgetCents}
	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		return nil, notebookOutput{}, err
	}
	sections := make([]notebooks.SectionInput, 0, len(in.Sections))
	for _, name := range in.Sections {
		s := notebooks.SectionInput{Name: name}
		s.Normalize()
		if ok, err := s.IsValid(); !ok {
			return nil, notebookOutput{}, err
		}
		sections = append(sections, s)
	}
	id, err := notebooks.R().Create(user.ID, input)
	if err != nil {
		return nil, notebookOutput{}, toolErr(err, "notebook_create")
	}
	for _, s := range sections {
		if _, err := notebooks.R().CreateSection(user.ID, id, s); err != nil && !errors.Is(err, notebooks.ErrSectionNameTaken) {
			return nil, notebookOutput{}, toolErr(err, "notebook_create.section")
		}
	}
	return notebookDetailOutput(user.ID, id)
}

func toolNotebookUpdate(ctx context.Context, _ *mcpsdk.CallToolRequest, in notebookUpdateInput) (*mcpsdk.CallToolResult, notebookOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, notebookOutput{}, errUnauthenticated
	}
	id, err := resolveNotebook(user.ID, in.Notebook)
	if err != nil {
		return nil, notebookOutput{}, err
	}
	nb, found, err := notebooks.R().Get(user.ID, id)
	if err != nil {
		return nil, notebookOutput{}, toolErr(err, "notebook_update")
	}
	if !found {
		return nil, notebookOutput{}, errors.New("notebook not found")
	}
	input := notebooks.Input{
		Name: nb.Name, Description: nb.Description, Color: nb.Color, Icon: nb.Icon,
		BudgetCents: nb.BudgetCents, Currency: nb.Currency, Archived: nb.ArchivedAt != nil,
	}
	set(&input.Name, in.Name)
	set(&input.Description, in.Description)
	set(&input.Currency, in.Currency)
	set(&input.Archived, in.Archived)
	setBudget(&input.BudgetCents, in.BudgetCents)
	input.Normalize()
	if ok, err := input.IsValid(); !ok {
		return nil, notebookOutput{}, err
	}
	if err := notebooks.R().Update(user.ID, id, input); err != nil {
		return nil, notebookOutput{}, toolErr(err, "notebook_update")
	}
	return notebookDetailOutput(user.ID, id)
}

func toolNotebookDelete(ctx context.Context, _ *mcpsdk.CallToolRequest, in notebookRefInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, deleteOutput{}, errUnauthenticated
	}
	id, err := resolveNotebook(user.ID, in.Notebook)
	if err != nil {
		return nil, deleteOutput{}, err
	}
	if err := notebooks.R().Delete(user.ID, id); err != nil {
		return nil, deleteOutput{}, toolErr(err, "notebook_delete")
	}
	return nil, deleteOutput{Deleted: true}, nil
}

func toolNotebookAddPurchase(ctx context.Context, _ *mcpsdk.CallToolRequest, in notebookAddInput) (*mcpsdk.CallToolResult, notebookOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, notebookOutput{}, errUnauthenticated
	}
	id, err := resolveNotebook(user.ID, in.Notebook)
	if err != nil {
		return nil, notebookOutput{}, err
	}
	purchaseID, err := uuid.Parse(in.PurchaseID)
	if err != nil {
		return nil, notebookOutput{}, fmt.Errorf("invalid purchaseId %q", in.PurchaseID)
	}
	entry := notebooks.EntryInput{PurchaseID: purchaseID, Note: in.Note, Status: in.Status}
	for _, raw := range in.ItemIDs {
		itemID, err := uuid.Parse(raw)
		if err != nil {
			return nil, notebookOutput{}, fmt.Errorf("invalid item id %q", raw)
		}
		entry.ItemIDs = append(entry.ItemIDs, itemID)
	}
	if ok, err := entry.IsValid(); !ok {
		return nil, notebookOutput{}, err
	}
	if entry.SectionID, err = resolveCreateSection(user.ID, id, in.Section); err != nil {
		return nil, notebookOutput{}, err
	}
	if _, err := notebooks.R().AddEntries(user.ID, id, entry); err != nil {
		return nil, notebookOutput{}, toolErr(err, "notebook_add_purchase")
	}
	return notebookDetailOutput(user.ID, id)
}

func toolNotebookAddSubscription(ctx context.Context, _ *mcpsdk.CallToolRequest, in notebookAddSubscriptionInput) (*mcpsdk.CallToolResult, notebookOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, notebookOutput{}, errUnauthenticated
	}
	id, err := resolveNotebook(user.ID, in.Notebook)
	if err != nil {
		return nil, notebookOutput{}, err
	}
	subID, err := uuid.Parse(in.SubscriptionID)
	if err != nil {
		return nil, notebookOutput{}, fmt.Errorf("invalid subscriptionId %q", in.SubscriptionID)
	}
	entry := notebooks.EntryInput{SubscriptionID: &subID, Note: in.Note, Status: in.Status}
	if ok, err := entry.IsValid(); !ok {
		return nil, notebookOutput{}, err
	}
	if entry.SectionID, err = resolveCreateSection(user.ID, id, in.Section); err != nil {
		return nil, notebookOutput{}, err
	}
	if _, err := notebooks.R().AddEntries(user.ID, id, entry); err != nil {
		return nil, notebookOutput{}, toolErr(err, "notebook_add_subscription")
	}
	return notebookDetailOutput(user.ID, id)
}

func toolNotebookUpdateEntry(ctx context.Context, _ *mcpsdk.CallToolRequest, in notebookUpdateEntryInput) (*mcpsdk.CallToolResult, notebookOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, notebookOutput{}, errUnauthenticated
	}
	id, err := resolveNotebook(user.ID, in.Notebook)
	if err != nil {
		return nil, notebookOutput{}, err
	}
	entryID, err := uuid.Parse(in.EntryID)
	if err != nil {
		return nil, notebookOutput{}, fmt.Errorf("invalid entryId %q", in.EntryID)
	}
	patch := notebooks.EntryPatch{}
	if in.Section != nil {
		sectionID, err := resolveCreateSection(user.ID, id, *in.Section)
		if err != nil {
			return nil, notebookOutput{}, err
		}
		patch.SectionID.Present, patch.SectionID.Value = true, sectionID
	}
	if in.Status != "" {
		patch.Status.Present, patch.Status.Value = true, in.Status
	}
	if in.Note != nil {
		patch.Note.Present, patch.Note.Value = true, *in.Note
	}
	if ok, err := patch.IsValid(); !ok {
		return nil, notebookOutput{}, err
	}
	if err := notebooks.R().UpdateEntry(user.ID, id, entryID, patch); err != nil {
		return nil, notebookOutput{}, toolErr(err, "notebook_update_entry")
	}
	return notebookDetailOutput(user.ID, id)
}

func toolNotebookRemoveEntry(ctx context.Context, _ *mcpsdk.CallToolRequest, in notebookEntryInput) (*mcpsdk.CallToolResult, notebookOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, notebookOutput{}, errUnauthenticated
	}
	id, err := resolveNotebook(user.ID, in.Notebook)
	if err != nil {
		return nil, notebookOutput{}, err
	}
	entryID, err := uuid.Parse(in.EntryID)
	if err != nil {
		return nil, notebookOutput{}, fmt.Errorf("invalid entryId %q", in.EntryID)
	}
	if err := notebooks.R().DeleteEntry(user.ID, id, entryID); err != nil {
		return nil, notebookOutput{}, toolErr(err, "notebook_remove_entry")
	}
	return notebookDetailOutput(user.ID, id)
}

// --- helpers -----------------------------------------------------------------

func notebookDetailOutput(userID, id uuid.UUID) (*mcpsdk.CallToolResult, notebookOutput, error) {
	d, found, err := notebooks.LoadDetail(userID, id)
	if err != nil {
		return nil, notebookOutput{}, toolErr(err, "notebook_get")
	}
	if !found {
		return nil, notebookOutput{}, errors.New("notebook not found")
	}
	return nil, notebookOutput{Notebook: toNotebookDetailDTO(d)}, nil
}

// resolveNotebook finds one of the user's notebooks by id or name (case-insensitive). Two
// notebooks may have the same name: the id is then required.
func resolveNotebook(userID uuid.UUID, ref string) (uuid.UUID, error) {
	list, err := notebooks.R().List(userID)
	if err != nil {
		return uuid.Nil, toolErr(err, "resolve_notebook")
	}
	i, err := findByRef("notebook", ref, len(list), func(i int) (uuid.UUID, string) { return list[i].ID, list[i].Name })
	if err != nil {
		return uuid.Nil, err
	}
	return list[i].ID, nil
}

// resolveExistingNotebooks maps notebook names/ids to the ids of the user's
// notebooks, dropping unknown ones.
func resolveExistingNotebooks(userID uuid.UUID, refs []string) ([]uuid.UUID, error) {
	list, err := notebooks.R().List(userID)
	if err != nil {
		return nil, toolErr(err, "list_notebooks")
	}
	var ids []uuid.UUID
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		id, parseErr := uuid.Parse(ref)
		for _, nb := range list {
			if (parseErr == nil && nb.ID == id) || strings.EqualFold(nb.Name, ref) {
				ids = append(ids, nb.ID)
				break
			}
		}
	}
	return ids, nil
}

// resolveCreateSection finds a section of the notebook by name, creating it when
// new; nil for an empty name.
func resolveCreateSection(userID, notebookID uuid.UUID, name string) (*uuid.UUID, error) {
	in := notebooks.SectionInput{Name: name}
	in.Normalize()
	if in.Name == "" {
		return nil, nil
	}
	sections, err := notebooks.R().ListSections(userID, notebookID)
	if err != nil {
		return nil, toolErr(err, "list_sections")
	}
	for _, s := range sections {
		if strings.EqualFold(s.Name, in.Name) {
			id := s.ID
			return &id, nil
		}
	}
	if ok, err := in.IsValid(); !ok {
		return nil, err
	}
	id, err := notebooks.R().CreateSection(userID, notebookID, in)
	if err != nil {
		return nil, toolErr(err, "create_section")
	}
	return &id, nil
}
