package mcp

import (
	"context"
	"os"
	"testing"

	"github.com/Zapharaos/purch-backend/internal/app"
	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/auth/permissions"
	"github.com/Zapharaos/purch-backend/internal/auth/roles"
	"github.com/Zapharaos/purch-backend/internal/auth/users"
	"github.com/Zapharaos/purch-backend/internal/notebooks"
	"github.com/Zapharaos/purch-backend/internal/payments"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/wishlists"
	"github.com/Zapharaos/purch-backend/migrations"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
)

// ptr is a tiny helper for building the optional-pointer patch fields.
func ptr[T any](v T) *T { return &v }

// setupMCP wires the global purchases repository onto the test database
// (PURCH_TEST_DB_DSN), migrates the schema, provisions an isolated user and
// returns a context carrying that authenticated user — exactly the shape the MCP
// Middleware injects. It SKIPs when no DSN is configured, so the default
// `go test ./...` run stays hermetic (no DB required).
func setupMCP(t *testing.T) context.Context {
	t.Helper()

	dsn := os.Getenv("PURCH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PURCH_TEST_DB_DSN not set; skipping MCP DB integration tests")
	}

	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := migrations.Migrate(db.DB); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	t.Cleanup(purchases.ReplaceGlobals(purchases.NewPostgresRepository(db)))
	t.Cleanup(payments.ReplaceGlobals(payments.NewPostgresRepository(db)))
	t.Cleanup(notebooks.ReplaceGlobals(notebooks.NewPostgresRepository(db)))
	t.Cleanup(wishlists.ReplaceGlobals(wishlists.NewPostgresRepository(db)))
	t.Cleanup(users.ReplaceGlobals(users.NewPostgresRepository(db)))
	t.Cleanup(roles.ReplaceGlobals(roles.NewPostgresRepository(db)))
	t.Cleanup(permissions.ReplaceGlobals(permissions.NewPostgresRepository(db)))
	// Not restored: the middleware still uses it in the background after the answer.
	mcptokens.ReplaceGlobals(mcptokens.NewPostgresRepository(db))

	// An isolated user per run — purchases reference it (FK ON DELETE CASCADE), so
	// deleting the user at teardown also cleans up everything created here.
	userID := uuid.New()
	if _, err := db.Exec(
		`INSERT INTO users (id, email, password, first_name, last_name, updated_at)
		 VALUES ($1, $2, 'x', 'Test', 'User', now())`,
		userID, "mcp-test-"+userID.String()+"@example.test",
	); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM users WHERE id = $1`, userID) })

	return context.WithValue(context.Background(), app.ContextKeyUser,
		users.UserWithRoles{User: users.User{ID: userID}})
}

// TestMCPPurchaseLifecycle drives the purchase tool handlers end-to-end against a
// real database: create → get → list → patch → delete, plus references resolved
// by name and the not-found path after deletion.
func TestMCPPurchaseLifecycle(t *testing.T) {
	ctx := setupMCP(t)

	// create — references (brand/category/tag) are resolved/created by name.
	_, created, err := toolPurchaseCreate(ctx, nil, purchaseCreateInput{
		Label:            "AirPods Pro",
		Brand:            "Apple",
		Category:         "tech",
		Tags:             []string{"gift"},
		Currency:         "EUR",
		PriceCents:       24900,
		RetailPriceCents: 27900,
		CashbackCents:    1200,
		Status:           purchases.StatusPaid,
		PurchasedAt:      "2026-07-03",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	id := created.Purchase.ID
	if id == "" {
		t.Fatal("create returned empty id")
	}
	if created.Purchase.Brand != "Apple" || created.Purchase.Category != "tech" {
		t.Errorf("create references not resolved: brand=%q category=%q", created.Purchase.Brand, created.Purchase.Category)
	}
	if created.Purchase.FinalCostCents != 23700 {
		t.Errorf("finalCost = %d, want 23700", created.Purchase.FinalCostCents)
	}

	// get
	_, got, err := toolPurchaseGet(ctx, nil, purchaseIDInput{ID: id})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Purchase.Label != "AirPods Pro" || len(got.Purchase.Tags) != 1 {
		t.Errorf("get mismatch: %+v", got.Purchase)
	}

	// list — scoped to our fresh user, so it holds exactly the one purchase.
	_, listed, err := toolPurchaseList(ctx, nil, purchaseListInput{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if listed.Total < 1 || len(listed.Items) < 1 {
		t.Errorf("list total=%d items=%d, want >=1", listed.Total, len(listed.Items))
	}

	// patch — rename and advance status.
	_, patched, err := toolPurchasePatch(ctx, nil, purchasePatchInput{
		ID:     id,
		Label:  ptr("Renamed"),
		Status: ptr(purchases.StatusReceived),
	})
	if err != nil {
		t.Fatalf("patch: %v", err)
	}
	if patched.Purchase.Label != "Renamed" || patched.Purchase.Status != purchases.StatusReceived {
		t.Errorf("patch not applied: %+v", patched.Purchase)
	}

	// delete
	_, del, err := toolPurchaseDelete(ctx, nil, purchaseIDInput{ID: id})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if !del.Deleted {
		t.Error("delete: Deleted = false")
	}

	// get after delete → not found (a user-facing error, not internal)
	if _, _, err := toolPurchaseGet(ctx, nil, purchaseIDInput{ID: id}); err == nil {
		t.Error("get after delete: expected not-found error, got nil")
	}
}
