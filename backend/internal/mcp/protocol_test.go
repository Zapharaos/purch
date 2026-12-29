package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/linkpreview"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/Zapharaos/purch-backend/internal/wishlists"
	"github.com/google/uuid"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tests of this file call the tools as a client does: over HTTP, with a token. Only this
// path goes through the authentication and validates the arguments against the schemas.

type bearerTransport string

func (token bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(token))
	return http.DefaultTransport.RoundTrip(r)
}

// newUser provisions a user, wires the repositories and returns the id of the user.
func newUser(t *testing.T) uuid.UUID {
	t.Helper()
	user, _ := userFromCtx(setupMCP(t))
	return user.ID
}

// connect opens a client session authenticated with a new token of the user.
func connect(t *testing.T, token mcptokens.MCPToken) *mcpsdk.ClientSession {
	t.Helper()
	plaintext := mcptokens.NewPlaintextToken()
	if token.ID == uuid.Nil {
		token.ID = uuid.New()
	}
	token.Name, token.TokenHash = "test", mcptokens.HashToken(plaintext)
	if err := mcptokens.R().Create(token); err != nil {
		t.Fatalf("create token: %v", err)
	}
	server := httptest.NewServer(Middleware(NewHandler()))
	t.Cleanup(server.Close)

	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcpsdk.StreamableClientTransport{
		Endpoint:             server.URL,
		HTTPClient:           &http.Client{Transport: bearerTransport(plaintext)},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

type args = map[string]any

// call runs a tool and returns its answer and, if it failed, the error shown to the agent.
func call[Out any](t *testing.T, s *mcpsdk.ClientSession, tool string, in args) (out Out, toolError string) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcpsdk.CallToolParams{Name: tool, Arguments: in})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if res.IsError {
		return out, res.Content[0].(*mcpsdk.TextContent).Text
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	return out, ""
}

// mustCall is call for a tool that has to succeed.
func mustCall[Out any](t *testing.T, s *mcpsdk.ClientSession, tool string, in args) Out {
	t.Helper()
	out, toolError := call[Out](t, s, tool, in)
	if toolError != "" {
		t.Fatalf("%s: %s", tool, toolError)
	}
	return out
}

func createPurchase(t *testing.T, s *mcpsdk.ClientSession, in args) purchaseDTO {
	t.Helper()
	in["purchasedAt"] = "2026-07-03"
	return mustCall[purchaseOutput](t, s, "purchase_create", in).Purchase
}

// reads reports whether the name of a tool says that it changes nothing.
func reads(tool string) bool {
	for _, suffix := range []string{"_list", "_get", "_read", "_stats", "_vocabulary", "_suggestions"} {
		if strings.HasSuffix(tool, suffix) {
			return true
		}
	}
	return false
}

func TestProtocolToolHints(t *testing.T) {
	list, err := connect(t, mcptokens.MCPToken{UserID: newUser(t)}).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]map[string]string{} // of the activity of a token, by language
	for _, lang := range []string{"en", "fr"} {
		var file struct {
			MCP struct{ Tools map[string]string }
		}
		data, err := os.ReadFile("../../../ui/src/assets/i18n/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		labels[lang] = file.MCP.Tools
	}
	for _, tool := range list.Tools {
		if tool.Annotations == nil {
			t.Errorf("%s has no hints", tool.Name)
			continue
		}
		if tool.Annotations.ReadOnlyHint != reads(tool.Name) {
			t.Errorf("%s: readOnlyHint = %v", tool.Name, tool.Annotations.ReadOnlyHint)
		}
		if strings.HasSuffix(tool.Name, "_delete") && tool.Annotations.DestructiveHint != nil {
			t.Errorf("%s is not marked destructive", tool.Name)
		}
		for lang, tools := range labels {
			if !tool.Annotations.ReadOnlyHint && tools[tool.Name] == "" {
				t.Errorf("%s has no label mcp.tools.%s in %s.json", tool.Name, tool.Name, lang)
			}
		}
		if tool.OutputSchema != nil {
			t.Errorf("%s publishes the schema of its answer", tool.Name)
		}
	}
}

func TestProtocolReadOnlyToken(t *testing.T) {
	userID := newUser(t)
	id := createPurchase(t, connect(t, mcptokens.MCPToken{UserID: userID}), args{"label": "Mouse"}).ID
	s := connect(t, mcptokens.MCPToken{UserID: userID, ReadOnly: true})

	list, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) == 0 {
		t.Error("no tool offered")
	}
	for _, tool := range list.Tools {
		if !reads(tool.Name) {
			t.Errorf("%s is offered", tool.Name)
		}
	}

	// Calling a tool that is not offered must fail as well.
	if _, err := s.CallTool(context.Background(), &mcpsdk.CallToolParams{Name: "purchase_delete", Arguments: args{"id": id}}); err == nil {
		t.Error("purchase_delete was accepted")
	}
	mustCall[purchaseOutput](t, s, "purchase_get", args{"id": id})
}

func TestProtocolErrorsGuideTheAgent(t *testing.T) {
	s := connect(t, mcptokens.MCPToken{UserID: newUser(t)})
	purchase := createPurchase(t, s, args{"label": "Mouse", "priceCents": 1999})
	for _, tc := range []struct {
		tool, want string
		in         args
	}{
		{"purchase_get", "purchase not found", args{"id": uuid.NewString()}},
		{"purchase_create", "purchasedAt", args{"label": "x"}},
		{"purchase_patch", "purchase-status-invalid", args{"id": purchase.ID, "status": "lost"}},
		{"refund_add", "exceed the item's quantity", args{"purchaseId": purchase.ID, "amountCents": 1, "itemId": purchase.Items[0].ID, "quantity": 2}},
		{"reference_create", "reference-name-required", args{"kind": "brand", "name": " "}},
	} {
		if _, got := call[args](t, s, tc.tool, tc.in); !strings.Contains(got, tc.want) {
			t.Errorf("%s: error = %q, want it to contain %q", tc.tool, got, tc.want)
		}
	}
}

func TestProtocolOtherUserIsRefused(t *testing.T) {
	owner := connect(t, mcptokens.MCPToken{UserID: newUser(t)})
	purchase := createPurchase(t, owner, args{"label": "Mouse"}).ID
	refund := mustCall[refundOutput](t, owner, "refund_add", args{"purchaseId": purchase, "amountCents": 100}).Refund.ID
	subscription := mustCall[subscriptionOutput](t, owner, "subscription_create",
		args{"label": "Netflix", "amountCents": 1399, "intervalUnit": "month"}).Subscription.ID

	stranger := connect(t, mcptokens.MCPToken{UserID: newUser(t)})
	for _, tc := range []struct {
		tool string
		in   args
	}{
		{"purchase_get", args{"id": purchase}},
		{"purchase_patch", args{"id": purchase, "label": "Mine"}},
		{"purchase_delete", args{"id": purchase}},
		{"refund_add", args{"purchaseId": purchase, "amountCents": 1}},
		{"refund_delete", args{"refundId": refund}},
		{"debt_add", args{"purchaseId": purchase, "debtor": "Bob", "amountCents": 1}},
		{"resale_add", args{"purchaseId": purchase, "amountCents": 1}},
		{"subscription_update", args{"id": subscription, "label": "Mine"}},
		{"subscription_delete", args{"id": subscription}},
	} {
		if _, got := call[args](t, stranger, tc.tool, tc.in); !strings.Contains(got, "not found") {
			t.Errorf("%s: error = %q, want a not found", tc.tool, got)
		}
	}
}

func TestProtocolChangesAreRecorded(t *testing.T) {
	userID, tokenID := newUser(t), uuid.New()
	s := connect(t, mcptokens.MCPToken{ID: tokenID, UserID: userID})
	purchase := createPurchase(t, s, args{"label": "Mouse"}).ID
	mustCall[purchaseOutput](t, s, "purchase_get", args{"id": purchase}) // reading leaves nothing
	refund := mustCall[refundOutput](t, s, "refund_add", args{"purchaseId": purchase, "amountCents": 100}).Refund.ID
	mustCall[deleteOutput](t, s, "refund_delete", args{"refundId": refund})
	notebook := mustCall[notebookOutput](t, s, "notebook_create", args{"name": "PC"}).Notebook.ID
	mustCall[args](t, s, "notebook_add_purchase", args{"notebook": notebook, "purchaseId": purchase})
	mustCall[deleteOutput](t, s, "purchase_delete", args{"id": purchase})
	call[args](t, s, "purchase_delete", args{"id": purchase})
	call[args](t, s, "purchase_delete", args{"id": "my secret"})

	actions, err := mcptokens.R().ListActions(userID, tokenID, 50)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range actions {
		line := a.Tool
		if a.ResourceID != nil {
			line += " " + a.ResourceID.String()
		}
		if a.Failed {
			line += " failed"
		}
		got = append(got, line)
	}
	want := []string{ // newest first
		"purchase_delete failed",
		"purchase_delete " + purchase + " failed",
		"purchase_delete " + purchase,
		"notebook_add_purchase " + notebook,
		"notebook_create " + notebook,
		"refund_delete " + refund,
		"refund_add " + refund,
		"purchase_create " + purchase,
	}
	if !slices.Equal(got, want) {
		t.Errorf("history:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestProtocolEditsKeepTheRest(t *testing.T) {
	s := connect(t, mcptokens.MCPToken{UserID: newUser(t)})
	purchase := createPurchase(t, s, args{"items": []args{{"label": "Mouse", "quantity": 2, "unitPriceCents": 1000}}})
	id, item := purchase.ID, purchase.Items[0].ID

	debt := mustCall[debtOutput](t, s, "debt_add", args{"purchaseId": id, "debtor": "Bob", "amountCents": 500, "note": "half", "itemId": item, "quantity": 1}).Debt
	pending := mustCall[debtListOutput](t, s, "debt_list", args{}).Debts
	if len(pending) != 1 || pending[0].PurchaseID != id || pending[0].Currency != "EUR" {
		t.Errorf("pending debts = %+v", pending)
	}
	debt.ReceivedAt = "2026-08-01"
	got := mustCall[debtOutput](t, s, "debt_update", args{"purchaseId": id, "debtId": debt.ID, "receivedAt": "2026-08-01"}).Debt
	if !reflect.DeepEqual(got, debt) {
		t.Errorf("repaid debt = %+v, want %+v", got, debt)
	}
	if pending := mustCall[debtListOutput](t, s, "debt_list", args{}).Debts; len(pending) != 0 {
		t.Errorf("a repaid debt is still pending: %+v", pending)
	}
	debt.ReceivedAt = ""
	if got := mustCall[debtOutput](t, s, "debt_update", args{"purchaseId": id, "debtId": debt.ID, "receivedAt": ""}).Debt; !reflect.DeepEqual(got, debt) {
		t.Errorf("debt pending again = %+v, want %+v", got, debt)
	}

	refund := mustCall[refundOutput](t, s, "refund_add", args{"purchaseId": id, "amountCents": 300, "refundedAt": "2026-07-10", "itemId": item, "quantity": 1, "note": "late"}).Refund
	refund.AmountCents = 400
	mustCall[refundOutput](t, s, "refund_update", args{"purchaseId": id, "refundId": refund.ID, "amountCents": 400})
	if got := mustCall[refundListOutput](t, s, "refund_list", args{"purchaseId": id}).Refunds; len(got) != 1 || !reflect.DeepEqual(got[0], refund) {
		t.Errorf("refunds = %+v, want %+v", got, refund)
	}

	resale := mustCall[resaleOutput](t, s, "resale_add", args{"purchaseId": id, "amountCents": 900, "feesCents": 100, "soldAt": "2026-07-20", "itemIds": []string{item}, "quantity": 1, "buyer": "Ann"}).Resale
	resale.CommissionCents, resale.NetProceedsCents = 50, 750
	mustCall[resaleOutput](t, s, "resale_update", args{"purchaseId": id, "resaleId": resale.ID, "commissionCents": 50})
	if got := mustCall[resaleListOutput](t, s, "resale_list", args{"purchaseId": id}).Resales; len(got) != 1 || !reflect.DeepEqual(got[0], resale) {
		t.Errorf("resales = %+v, want %+v", got, resale)
	}

	if p := mustCall[purchaseOutput](t, s, "purchase_get", args{"id": id}).Purchase; p.RefundedCents != 400 || p.ResaleProceedsCents != 750 {
		t.Errorf("purchase totals: refunded %d, resale %d", p.RefundedCents, p.ResaleProceedsCents)
	}
}

func TestProtocolStatsByGroup(t *testing.T) {
	s := connect(t, mcptokens.MCPToken{UserID: newUser(t)})
	createPurchase(t, s, args{"label": "Mouse", "priceCents": 1000, "category": "Tech"})
	createPurchase(t, s, args{"label": "Keyboard", "priceCents": 2000, "category": "Tech"})
	createPurchase(t, s, args{"label": "Lamp", "priceCents": 500, "category": "Home"})

	stats := mustCall[purchaseStatsOutput](t, s, "purchase_stats", args{"groupBy": "category", "minPriceCents": 600})
	if stats.Count != 2 || len(stats.Groups) != 1 || stats.Groups[0].Label != "Tech" || stats.Groups[0].ByCurrency[0].TotalSpentCents != 3000 {
		t.Errorf("stats = %+v", stats)
	}
	if stats := mustCall[purchaseStatsOutput](t, s, "purchase_stats", args{}); stats.Count != 3 || stats.Groups != nil {
		t.Errorf("stats without groupBy = %+v", stats)
	}
	if _, got := call[args](t, s, "purchase_stats", args{"groupBy": "color"}); !strings.Contains(got, "cashbackStatus") {
		t.Errorf("error = %q, want the accepted values", got)
	}
}

func TestProtocolWishlists(t *testing.T) {
	userID := newUser(t)
	s := connect(t, mcptokens.MCPToken{UserID: userID})
	list := mustCall[wishlistOutput](t, s, "wishlist_create", args{"name": "Christmas", "budgetCents": 5000, "eventDate": "2030-12-25"}).Wishlist
	if list.Visibility != "private" {
		t.Errorf("visibility = %q", list.Visibility)
	}
	// Sharing and theming are done in the app: an edit must not undo them.
	id := uuid.MustParse(list.ID)
	if err := wishlists.R().Update(userID, id, wishlists.Input{Name: "Christmas", Visibility: "public", ThemeColor: "#112233", Currency: "EUR", ShowReservations: true}); err != nil {
		t.Fatal(err)
	}
	mustCall[wishlistOutput](t, s, "wishlist_update", args{"wishlist": "christmas", "name": "Xmas"})
	if w, _, err := wishlists.R().Get(userID, id); err != nil || w.Name != "Xmas" || w.Visibility != "public" || w.ThemeColor != "#112233" || !w.ShowReservations {
		t.Errorf("after an edit: %+v, %v", w, err)
	}

	item := mustCall[wishlistItemOutput](t, s, "wishlist_item_add", args{"wishlist": list.ID, "label": "Lamp", "section": "Home", "priceCents": 1500,
		"link": "https://example.com/lamp", "priority": 2, "quantity": 2, "tags": []string{"light"}, "note": "blue"}).Item
	item.Label = "Desk lamp"
	if got := mustCall[wishlistItemOutput](t, s, "wishlist_item_update", args{"wishlist": "Xmas", "itemId": item.ID, "label": "Desk lamp"}).Item; !reflect.DeepEqual(got, item) {
		t.Errorf("item = %+v, want %+v", got, item)
	}
	if p := mustCall[purchaseOutput](t, s, "wishlist_item_purchase", args{"wishlist": "Xmas", "itemId": item.ID}).Purchase; p.Label != "Desk lamp" || p.PriceCents != 3000 {
		t.Errorf("purchase = %+v", p)
	}
	if _, got := call[args](t, s, "wishlist_item_purchase", args{"wishlist": "Xmas", "itemId": item.ID}); !strings.Contains(got, "already-purchased") {
		t.Errorf("second purchase: %q", got)
	}

	stranger := connect(t, mcptokens.MCPToken{UserID: newUser(t)})
	for _, tool := range []string{"wishlist_get", "wishlist_delete", "wishlist_update"} {
		if _, got := call[args](t, stranger, tool, args{"wishlist": list.ID}); !strings.Contains(got, "not found") {
			t.Errorf("%s by someone else: %q", tool, got)
		}
	}

	mustCall[wishlistOutput](t, s, "wishlist_create", args{"name": "XMAS"})
	if _, got := call[args](t, s, "wishlist_delete", args{"wishlist": "xmas"}); !strings.Contains(got, "pass the id") {
		t.Errorf("deleting one of two lists of the same name: %q", got)
	}
	mustCall[deleteOutput](t, s, "wishlist_item_delete", args{"wishlist": list.ID, "itemId": item.ID})
	mustCall[deleteOutput](t, s, "wishlist_delete", args{"wishlist": list.ID})
}

func TestProtocolNotebookEdit(t *testing.T) {
	s := connect(t, mcptokens.MCPToken{UserID: newUser(t)})
	mustCall[notebookOutput](t, s, "notebook_create", args{"name": "PC", "description": "build", "budgetCents": 1000})
	if nb := mustCall[notebookOutput](t, s, "notebook_update", args{"notebook": "pc", "archived": true}).Notebook; !nb.Archived || nb.Description != "build" || nb.BudgetCents == nil {
		t.Errorf("archived notebook = %+v", nb)
	}
	if nb := mustCall[notebookOutput](t, s, "notebook_update", args{"notebook": "PC", "budgetCents": 0}).Notebook; !nb.Archived || nb.BudgetCents != nil {
		t.Errorf("notebook without budget = %+v", nb)
	}
	mustCall[deleteOutput](t, s, "notebook_delete", args{"notebook": "PC"})
	if _, got := call[args](t, s, "notebook_get", args{"notebook": "PC"}); !strings.Contains(got, "not found") {
		t.Errorf("deleted notebook: %q", got)
	}
}

func TestProtocolAttachmentFromURL(t *testing.T) {
	s := connect(t, mcptokens.MCPToken{UserID: newUser(t)})
	purchase := createPurchase(t, s, args{"label": "Mouse"}).ID
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(map[string]string{"/invoice.pdf": "%PDF-1.7", "/login": "<!DOCTYPE html><html></html>"}[r.URL.Path]))
	}))
	t.Cleanup(files.Close)
	upload := func(url string) string {
		_, toolError := call[args](t, s, "attachment_upload", args{"purchaseId": purchase, "fileName": "invoice.pdf", "url": url})
		return toolError
	}

	if got := upload(files.URL + "/invoice.pdf"); !strings.Contains(got, "could not be downloaded") {
		t.Errorf("private address: %q", got)
	}
	if got := upload("file:///etc/passwd"); !strings.Contains(got, "invalid url") {
		t.Errorf("local file: %q", got)
	}
	if got := upload(""); !strings.Contains(got, "either url or contentBase64") {
		t.Errorf("no content: %q", got)
	}

	previous := fileFetcher
	fileFetcher = linkpreview.New(linkpreview.Options{AllowPrivate: true})
	t.Cleanup(func() { fileFetcher = previous })
	t.Cleanup(storage.ReplaceGlobals(storage.NewLocalStorage(t.TempDir())))
	if got := upload(files.URL + "/login"); !strings.Contains(got, "web page") {
		t.Errorf("login page: %q", got)
	}
	if got := upload(files.URL + "/invoice.pdf"); got != "" {
		t.Fatalf("invoice: %q", got)
	}
	if got := mustCall[attachmentListOutput](t, s, "attachment_list", args{"purchaseId": purchase}).Attachments; len(got) != 1 || got[0].MimeType != "application/pdf" || got[0].SizeBytes != 8 {
		t.Errorf("attachments = %+v", got)
	}
}
