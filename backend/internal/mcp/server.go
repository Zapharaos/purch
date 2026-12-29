package mcp

import (
	"net/http"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// serverVersion is advertised to MCP clients during initialize.
const serverVersion = "1.0.0"

// NewHandler builds the MCP server, registers every purchases tool and returns a
// stateless Streamable-HTTP handler ready to be mounted in the router. Stateless
// mode means each HTTP request is self-contained, so the per-request user injected
// by Middleware is the one seen by the tool handlers.
func NewHandler() http.Handler {
	server := mcpsdk.NewServer(&mcpsdk.Implementation{
		Name:    "purch",
		Title:   "Purch — purchases & cashback tracker",
		Version: serverVersion,
	}, nil)

	registerTools(server)

	return mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return server },
		&mcpsdk.StreamableHTTPOptions{
			Stateless:    true,
			JSONResponse: true,
		},
	)
}

// registerTools wires every tool onto the server. Descriptions are written for an
// LLM: they state what the tool does and the important conventions (cents, dates,
// references by name).
func registerTools(s *mcpsdk.Server) {
	// Purchases
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "purchase_list",
		Description: "List and search the user's purchases with structured filters (status, dates, price range, refunded, brand/platform/broker and category/tag names), sorting and pagination. The free-text `query` searches broadly: label, order number, note, link, payment method, reference names (brand/platform/broker/category/tag) and the extracted text of attached documents (e.g. invoice PDFs). Returns a page of purchases plus the total match count.",
	}, toolPurchaseList)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "purchase_get",
		Description: "Get a single purchase by id, including its computed amounts (final cost, margin, cashback rate, ROI) and its category and tags.",
	}, toolPurchaseGet)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "purchase_create",
		Description: "Create a purchase. Monetary fields are in integer cents; dates are YYYY-MM-DD; brand/platform/broker/category/tag are passed by name and created automatically if new. purchasedAt is required. The price is computed from items[] (quantity × unit price) and adjustments[] (shipping/tax/discount/gift_card); if items[] is omitted, priceCents/retailPriceCents create a single item.",
	}, toolPurchaseCreate)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "purchase_patch",
		Description: "Partially update a purchase: only the provided fields change. Reference fields accept a name (created if new); an empty string clears a brand/platform/broker/category; tags replace the whole set (empty array clears). Prices are computed, not patchable directly: to change amounts, send items[] (with each kept item's id, to keep its links); adjustments[] replace all shipping/tax/discount lines when sent in the same call, and are kept when omitted (send [] to clear them).",
	}, toolPurchasePatch)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "purchase_delete",
		Description: "Delete (soft-delete) a purchase by id.",
	}, toolPurchaseDelete)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "purchase_stats",
		Description: "Aggregate financial totals (spent, retail, cashback, refunded, net cost, margin) over the purchases matching the same filters as purchase_list, broken down by currency (amounts of different currencies are never summed together). Pagination and sorting are ignored.",
	}, toolPurchaseStats)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "purchase_vocabulary",
		Description: "Return the controlled vocabularies: valid purchase statuses, cashback statuses, reference kinds, attachment types and sortable fields. Call this first if unsure which values are accepted.",
	}, toolPurchaseVocabulary)

	// References
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "reference_list",
		Description: "List the user's references of a given kind (brand, platform, broker, category or tag), with their ids, names and colors.",
	}, toolReferenceList)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "reference_create",
		Description: "Create a reference (brand/platform/broker/category/tag). Usually unnecessary since purchase tools create references by name, but useful to set a color up front.",
	}, toolReferenceCreate)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "reference_update",
		Description: "Rename a reference or change its color, by id.",
	}, toolReferenceUpdate)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "reference_delete",
		Description: "Delete a reference by id. Purchases keep their other data; the removed reference is simply unlinked.",
	}, toolReferenceDelete)

	// Attachments (documents)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "attachment_list",
		Description: "List the documents (invoices, payment/cashback proofs) attached to a purchase.",
	}, toolAttachmentList)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "attachment_read",
		Description: "Read a document's bytes, returned base64-encoded together with its file name and MIME type. Large files are rejected — download them via the HTTP API instead.",
	}, toolAttachmentRead)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "attachment_upload",
		Description: "Attach a document to a purchase by uploading base64-encoded bytes. type defaults to 'invoice'.",
	}, toolAttachmentUpload)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "attachment_delete",
		Description: "Delete a document (metadata and stored file) by attachment id.",
	}, toolAttachmentDelete)

	// Refunds
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "refund_add",
		Description: "Record a refund on a purchase (possibly partial, and optionally scoped to a single item via itemId, with quantity = how many units of it; the amount stays what is entered). Refunds accumulate; the purchase's refundedCents is their sum. amountCents must be > 0; refundedAt defaults to today.",
	}, toolRefundAdd)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "refund_list",
		Description: "List the refunds recorded on a purchase, with their amounts, dates and optional item scope.",
	}, toolRefundList)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "refund_delete",
		Description: "Delete a refund by id; the purchase's refundedCents is recomputed.",
	}, toolRefundDelete)

	// Debts (money a person owes the user for a purchase)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "debt_add",
		Description: "Record money a person owes the user for a purchase (distinct from merchant refunds), optionally for one item (itemId) and a number of its units (quantity, informational). amountCents must be > 0; receivedAt marks it repaid.",
	}, toolDebtAdd)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "debt_list",
		Description: "List what people owe the user for a purchase: debtor, amount, expected / received dates, optional item and quantity.",
	}, toolDebtList)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "debt_delete",
		Description: "Delete a debt by id.",
	}, toolDebtDelete)

	// Resales (sale events)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "resale_add",
		Description: "Record a resale on a purchase (optionally scoped to one or several items via itemIds; with exactly one item, quantity = how many units of it were sold). amountCents is the gross sale price (>= 0; 0 for an item given away); commissionCents and feesCents (>= 0) are deducted to get net proceeds; buyer records who bought it or the platform it was sold on. Resales accumulate; the purchase's resaleProceedsCents is the sum of net proceeds, driving realizedMargin. soldAt defaults to today.",
	}, toolResaleAdd)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "resale_list",
		Description: "List the resales recorded on a purchase, with gross amount, commission, fees, net proceeds, date and optional item scope.",
	}, toolResaleList)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "resale_delete",
		Description: "Delete a resale by id; the purchase's resaleProceedsCents is recomputed.",
	}, toolResaleDelete)

	// Subscriptions (recurring purchases)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_create",
		Description: "Create a recurring purchase template (subscription). intervalUnit ∈ day/week/month/year; amountCents is the recurring charge; brand/platform/broker/category/tag are passed by name. A background job generates a purchase per due occurrence.",
	}, toolSubscriptionCreate)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_list",
		Description: "List the user's subscriptions with their schedule (next occurrence, interval, active state).",
	}, toolSubscriptionList)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_get",
		Description: "Get a subscription by id.",
	}, toolSubscriptionGet)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_update",
		Description: "Partially update a subscription: only the provided fields change. References are passed by name; an empty string clears a brand/platform/broker/category or an end date. Does not change already-generated purchases.",
	}, toolSubscriptionUpdate)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_delete",
		Description: "Delete a subscription; already-generated purchases are kept (their link is cleared).",
	}, toolSubscriptionDelete)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_generate",
		Description: "Immediately generate the purchase of the subscription's NEXT occurrence (even if it is in the future), advancing its schedule. Fails if the subscription is not active.",
	}, toolSubscriptionGenerate)

	// Notebooks
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "notebook_list",
		Description: "List the user's notebooks: per-project mini ledgers (e.g. 'My PC build') grouping purchases, each with its sections (the notebook's own labels: CPU, GPU, RAM…), purchase count, totals per currency and budget status. A purchase filed in a notebook also stays in the global purchase list.",
	}, toolNotebookList)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "notebook_get",
		Description: "Get one notebook (by name or id) with its entries — whole purchases or single items of a purchase — what each one cost (price, cashback, refunds, resales, final and net cost, in cents), and totals per section and overall, plus current totals for the parts still in use (the current build). Item amounts include their share of order-level shipping/discounts, cashback and refunds.",
	}, toolNotebookGet)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "notebook_create",
		Description: "Create a notebook, optionally with a budget (cents) and an ordered list of section names.",
	}, toolNotebookCreate)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "notebook_add_purchase",
		Description: "File an existing purchase in a notebook: the whole purchase, or only some of its items (itemIds from purchase_get), optionally under a section (by name, created if new) and with a status (default in_use). A purchase is filed either whole or item by item in a given notebook, never both.",
	}, toolNotebookAddPurchase)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "notebook_add_subscription",
		Description: "File a subscription in a notebook (e.g. the cloud backup of a NAS). The entry then counts every purchase the subscription generated, past and future (charges also filed on their own are not counted twice), and its running monthly/yearly cost appears under the notebook's recurring totals while it is active and in use.",
	}, toolNotebookAddSubscription)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "notebook_update_entry",
		Description: "Update a notebook entry: move it to another section (by name, created if new; empty = no section), set its status (in_use = part of the current build, replaced, sold = sold or given away, lost = broken/thrown away, returned = sent back to the seller, refunded) and/or its note. Omitted fields are kept.",
	}, toolNotebookUpdateEntry)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "notebook_remove_entry",
		Description: "Remove an entry from a notebook. The purchase itself is untouched.",
	}, toolNotebookRemoveEntry)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_catch_up",
		Description: "Generate purchases for every due occurrence (on or before today) of an active subscription. Idempotent per occurrence. Returns how many were created.",
	}, toolSubscriptionCatchUp)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_pause",
		Description: "Pause an active subscription (optional date, default today). Nothing is generated while paused.",
	}, toolSubscriptionPause)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_resume",
		Description: "Resume a paused subscription (optional date, default today); the next occurrence becomes the first schedule date on or after it. Skipped occurrences are not generated.",
	}, toolSubscriptionResume)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_cancel",
		Description: "Cancel a subscription with an optional date and reason; generation ends.",
	}, toolSubscriptionCancel)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_stats",
		Description: "Statistics of a subscription: total spent / cashback, occurrence count, monthly & yearly cost, price change %, cumulative spend, price history and generated purchases.",
	}, toolSubscriptionStats)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_version_list",
		Description: "List a subscription's price/plan versions (effectiveFrom ascending).",
	}, toolSubscriptionVersionList)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_version_upsert",
		Description: "Add a price/plan version to a subscription (or edit one when versionId is given). apply=true also rewrites the amounts of generated, unlocked purchases with an occurrence on or after effectiveFrom; use preview=true first to see the affected purchases without writing.",
	}, toolSubscriptionVersionUpsert)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_version_delete",
		Description: "Delete a subscription version (the last one cannot be deleted). apply=true recomputes the affected unlocked generated purchases.",
	}, toolSubscriptionVersionDelete)
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "subscription_suggestions",
		Description: "Detect recurring purchases not yet linked to a subscription (same brand or label, similar amounts, weekly/monthly/yearly gaps).",
	}, toolSubscriptionSuggestions)
}
