package handlers

import (
	"strings"
	"testing"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/google/uuid"
	"github.com/spf13/viper"
)

func TestResolveTokenExpiry(t *testing.T) {
	viper.SetConfigFile("../../config/config.yaml")
	t.Cleanup(viper.Reset)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	days := func(n int) *int { return &n }
	for name, tc := range map[string]struct {
		requested *int
		want      int // 0 = never expires
	}{
		"omitted":  {nil, 90},
		"explicit": {days(7), 7},
		"never":    {days(0), 0},
		"too long": {days(1000), 365},
	} {
		got := resolveTokenExpiry(tc.requested)
		if tc.want == 0 {
			if got != nil {
				t.Errorf("%s: expires at %v, want never", name, got)
			}
			continue
		}
		if got == nil || got.Sub(time.Now().AddDate(0, 0, tc.want)).Abs() > time.Minute {
			t.Errorf("%s: expires at %v, want in %d days", name, got, tc.want)
		}
	}
}

func TestTokenActivityIsForItsOwner(t *testing.T) {
	newTestDB(t)
	owner, other := newTestUser(t), newTestUser(t)
	token := mcptokens.MCPToken{ID: uuid.New(), UserID: owner.ID, Name: "Claude", TokenHash: uuid.NewString()}
	if err := mcptokens.R().Create(token); err != nil {
		t.Fatal(err)
	}
	if err := mcptokens.R().RecordAction(token.ID, mcptokens.Action{Tool: "purchase_delete"}); err != nil {
		t.Fatal(err)
	}

	wantAnswer(t, call(ListMCPTokenActivity, owner, token.ID.String(), ""), 200, `"tool":"purchase_delete","failed":false`)
	if rec := call(ListMCPTokenActivity, other, token.ID.String(), ""); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("someone else reads %s", rec.Body)
	}
}

func TestAssistantChangesForAdmins(t *testing.T) {
	newTestDB(t)
	owner, reader := newTestUser(t), newTestUser(t, "admin.audit.read")
	token := mcptokens.MCPToken{ID: uuid.New(), UserID: owner.ID, Name: "Token " + uuid.NewString(), TokenHash: uuid.NewString()}
	if err := mcptokens.R().Create(token); err != nil {
		t.Fatal(err)
	}
	purchase := uuid.New()
	for _, a := range []mcptokens.Action{{Tool: "purchase_create", ResourceID: &purchase}, {Tool: "refund_add"}, {Tool: "purchase_delete", Failed: true}} {
		if err := mcptokens.R().RecordAction(token.ID, a); err != nil {
			t.Fatal(err)
		}
	}
	if rec := call(ListAssistantChangesAdmin, owner, "", ""); rec.Code != 403 {
		t.Errorf("without the permission: status %d", rec.Code)
	}
	wantAnswer(t, call(ListAssistantChangesAdmin, reader, "", ""), 200, `"tokenName":"`+token.Name)

	tomorrow := time.Now().AddDate(0, 0, 1)
	for name, tc := range map[string]struct {
		filter mcptokens.ActionFilter
		total  int
		first  string // tool
	}{
		"token":    {mcptokens.ActionFilter{Search: strings.ToLower(token.Name)}, 3, "purchase_delete"},
		"email":    {mcptokens.ActionFilter{Search: owner.Email}, 3, "purchase_delete"},
		"resource": {mcptokens.ActionFilter{Search: purchase.String()}, 1, "purchase_create"},
		"page":     {mcptokens.ActionFilter{Search: token.Name, Page: 2, PageSize: 2}, 3, "purchase_create"},
		"until":    {mcptokens.ActionFilter{Search: token.Name, To: &tomorrow}, 3, "purchase_delete"},
		"from":     {mcptokens.ActionFilter{Search: token.Name, From: &tomorrow}, 0, ""},
	} {
		page, err := mcptokens.R().ListAllActions(tc.filter)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		first := ""
		if len(page.Items) > 0 {
			first = page.Items[0].Tool
			if page.Items[0].UserID != owner.ID || page.Items[0].UserEmail != owner.Email {
				t.Errorf("%s: user of %+v", name, page.Items[0])
			}
		}
		if page.Total != tc.total || first != tc.first {
			t.Errorf("%s: total %d, first %q, want %d and %q", name, page.Total, first, tc.total, tc.first)
		}
	}
}
