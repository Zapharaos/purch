package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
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
