# MCP server — purchases

Purch ships a [Model Context Protocol](https://modelcontextprotocol.io) server that
exposes the **purchases** domain to LLM agents (Claude Desktop, the MCP Inspector,
or any MCP-capable client). An agent can create, read, search, update and delete
purchases, manage their references (brands / platforms / brokers / categories /
tags) and read & write documents (invoices, payment/cashback proofs).

Everything is scoped to the user who owns the MCP token: a token can only ever see
and modify that user's own data.

- **Endpoint:** `POST /api/v1/mcp` (Streamable HTTP, stateless, JSON responses)
- **Auth:** a dedicated **MCP token** in the `Authorization: Bearer <token>` header
- **Transport note:** the server does not use the JWT — MCP clients authenticate
  with a long-lived MCP token instead.

---

## 1. Mint an MCP token

MCP tokens are personal access tokens. They are hashed (HMAC-SHA256, keyed with
`mcp.token_secret`) before storage — the plaintext is shown **once**, at creation.

First log in to get a JWT, then create a token:

```bash
# 1. Login → JWT
JWT=$(curl -s -X POST http://localhost:3000/api/v1/auth/token \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin","password":"admin"}' | jq -r .token)

# 2. Create an MCP token (plaintext returned once)
curl -s -X POST http://localhost:3000/api/v1/user/mcp/tokens \
  -H "Authorization: Bearer $JWT" \
  -H 'Content-Type: application/json' \
  -d '{"name":"Claude Desktop","expiresDays":365}'
# → { "id": "...", "name": "Claude Desktop", "token": "purch_mcp_XXXX…", "expiresAt": "…" }
```

Management endpoints (JWT-authenticated):

| Method & path | Purpose |
|---|---|
| `POST /api/v1/user/mcp/tokens` | Create a token. Body: `{ "name": string, "expiresDays"?: number, "readOnly"?: boolean }`. Returns the plaintext once. |
| `GET /api/v1/user/mcp/tokens` | List your tokens (metadata only). |
| `DELETE /api/v1/user/mcp/tokens/{id}` | Revoke a token. |

`expiresDays` defaults to `mcp.default_expiry_days` (90) and is clamped to
`mcp.max_expiry_days` (365, see `config/config.yaml`). `0` means no expiry.

A token created with `readOnly: true` is only offered the tools that change nothing. The others do
not exist for it.

Every change made with a token is recorded for one year: the tool, what it acted on, the date and
whether it worked, never what was sent. The user reads the last ones in the profile, or with
`GET /api/v1/user/mcp/tokens/{id}/activity`. Administrators with `admin.audit.read` see those of
every user in the audit page.

---

## 2. Connect a client

### MCP Inspector (quickest sanity check)

```bash
npx @modelcontextprotocol/inspector
```

Choose **Streamable HTTP**, URL `http://<host>:3000/api/v1/mcp`, and add an
`Authorization` header with value `Bearer purch_mcp_…`. You should see the tool
list; try `purchase_vocabulary`.

### Claude Desktop

Claude Desktop talks to remote HTTP servers through the `mcp-remote` bridge. In
`claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "purch": {
      "command": "npx",
      "args": [
        "mcp-remote",
        "https://your-nas.example/api/v1/mcp",
        "--header", "Authorization: Bearer purch_mcp_XXXX"
      ]
    }
  }
}
```

### Raw HTTP (for scripting / debugging)

The endpoint speaks JSON-RPC 2.0. Example `tools/call`:

```bash
curl -s -X POST http://localhost:3000/api/v1/mcp \
  -H "Authorization: Bearer $MCP_TOKEN" \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -d '{
        "jsonrpc":"2.0","id":1,"method":"tools/call",
        "params":{"name":"purchase_vocabulary","arguments":{}}
      }'
```

---

## 3. Conventions

- **Money is integer cents.** `priceCents: 1999` means 19.99. This avoids
  floating-point rounding. Applies to every `*Cents` field.
- **Dates are `YYYY-MM-DD`** strings (e.g. `purchasedAt: "2026-07-03"`).
- **References are passed by name and auto-created.** Passing
  `brand: "Amazon"` (single) or `tags: ["tech", "gift"]` (many) resolves existing
  references (case-insensitive) or creates them. You rarely need the reference
  tools directly.
- **Computed fields** are returned read-only on every purchase: `finalCostCents`
  (price − cashback − refunded), `marginCents` (retail − finalCost),
  `cashbackRate` and `roi` (percentages), plus the *realized* counterparts
  `realizedMarginCents` / `realizedRoi` (based on actual `resaleProceedsCents`).
- Call **`purchase_vocabulary`** to discover valid statuses, reference kinds,
  attachment types and sortable fields.

---

## 4. Tool catalogue

### Purchases

| Tool | Description | Key arguments |
|---|---|---|
| `purchase_list` | Search/list with filters, sort, pagination. `query` is a broad free-text search (see below) | `statuses[]`, `cashbackStatuses[]`, `brand`, `platform`, `broker`, `categories[]`, `tags[]`, `dateFrom`, `dateTo`, `minPriceCents`, `maxPriceCents`, `refunded`, `query`, `sortBy`, `sortDir`, `limit`, `offset` |
| `purchase_get` | Fetch one purchase with relations | `id` |
| `purchase_create` | Create a purchase | `purchasedAt` (required), `label`, `brand`, `platform`, `broker`, `category`, `tags[]`, `currency`, `items[]`, `adjustments[]`, `priceCents`, `retailPriceCents`, `cashbackCents`, `refundedCents`, `status`, `cashbackStatus`, `expectedRefundAt`, `orderNumber`, `link`, `paymentMethods[]`, `note` |
| `purchase_patch` | Partial update (only sent fields change) | `id` + any create field **except prices** (computed). Empty string clears a brand/platform/broker/category; `tags`, `paymentMethods`, `items` and `adjustments` replace the whole set (empty array clears); `items` without `adjustments` keeps the existing adjustments, and an item sent with its `id` keeps its links |
| `purchase_delete` | Soft-delete | `id` |
| `purchase_stats` | Aggregate totals over the same filters as list, **broken down by currency** | same filter args as `purchase_list` (pagination/sort ignored), `groupBy?` |
| `purchase_vocabulary` | List valid statuses / cashback statuses / reference kinds / attachment & adjustment types / sort fields | — |

**Free-text `query`:** a single broad search across the label, order number, note,
link, payment method, **reference names** (brand/platform/broker/category/tag), **item labels**
and the **extracted text of attached documents**. So `query: "amazon"` finds purchases whose brand
is Amazon *and* those whose invoice merely mentions it. Everything else (status, dates, price
range, refunded, reference ids) stays in the dedicated structured filters, combined with `AND`.

**Price breakdown (`items` / `adjustments`):** a purchase's price is computed from its line
`items` (`quantity × unitPriceCents`) minus/plus its `adjustments`. Each adjustment has a `type`
(`shipping`, `tax`, `discount`, `gift_card`) and carries **either** `amountCents` **or** `percent`
(0–100, applied to its scope's subtotal). An adjustment applies to the whole purchase, or to a
single item via `itemIndex` (into the `items[]` array) — so two items can carry different discounts.
`shipping`/`tax` add to the total; `discount`/`gift_card` subtract; a `tax` line with
`taxIncluded: true` is informational only. In `purchase_create`, omitting `items` falls back to
`priceCents`/`retailPriceCents` as a single item. `priceCents`/`retailPriceCents` are computed and
cannot be patched — send `items` (+ `adjustments`) to change amounts.

**Status workflow:** `ordered → paid → received → cashback_requested → refunded →
closed`, plus `cancelled` and `disputed`. Setting the status to `refunded` without
an explicit timestamp stamps the refund time automatically.

**Cashback status** (`cashbackStatus`, tracked separately from the workflow status):
`none` (default), `expected` (cashback due, not yet claimed), `waiting` (claimed, awaiting
payment), `paid` (received), `rejected` (denied). Filter a list with `cashbackStatuses[]`.

**`purchase_stats` output:** a currency-agnostic `count` plus a `byCurrency` array; each entry
has its own totals (spent, retail, cashback, refunded, resale proceeds, net cost, potential
margin and realized margin). Amounts in different currencies are never summed together. With
`groupBy` (`month`, `category`, `brand`, `platform`, `broker` or `cashbackStatus`), `groups` holds
the same totals for each group.

### References

| Tool | Description | Key arguments |
|---|---|---|
| `reference_list` | List references of a kind | `kind` |
| `reference_create` | Create a reference (e.g. to set a color) | `kind`, `name`, `color?` |
| `reference_update` | Rename / recolor | `id`, `name`, `color?` |
| `reference_delete` | Delete (purchases keep their other data) | `id` |

`kind` ∈ `brand`, `platform`, `broker`, `payment_method` (catalog shared by all users: list and add only), `category`, `tag` (private).

### Refunds

| Tool | Description | Key arguments |
|---|---|---|
| `refund_add` | Record a refund on a purchase | `purchaseId`, `amountCents`, `refundedAt?`, `itemId?`, `note?` |
| `refund_list` | List a purchase's refunds | `purchaseId` |
| `refund_update` | Partial update of a refund | `purchaseId`, `refundId` + any `refund_add` field |
| `refund_delete` | Delete a refund | `refundId` |

Refunds are recorded as they happen and **accumulate**: several per purchase, possibly
**partial**, and optionally scoped to a single item via `itemId` (omit for a whole-purchase
refund). A purchase's `refundedCents` is the **sum** of its refunds and is not patchable
directly — add/remove refunds instead.

### Debts (money a person owes the user)

| Tool | Description | Key arguments |
|---|---|---|
| `debt_add` | Record what a person owes for a purchase | `purchaseId`, `debtor`, `amountCents`, `expectedAt?`, `receivedAt?`, `itemId?`, `quantity?`, `note?` |
| `debt_list` | List the debts of a purchase, or every pending debt when `purchaseId` is omitted | `purchaseId?` |
| `debt_update` | Partial update of a debt | `purchaseId`, `debtId` + any `debt_add` field |
| `debt_delete` | Delete a debt | `purchaseId`, `debtId` |

Debts are distinct from merchant refunds and do not change the cost of the purchase.
`receivedAt` marks a debt as repaid; `debt_update` with `receivedAt: ""` makes it pending again.

### Resales (sale events)

| Tool | Description | Key arguments |
|---|---|---|
| `resale_add` | Record a resale on a purchase | `purchaseId`, `amountCents`, `commissionCents?`, `feesCents?`, `soldAt?`, `itemIds?`, `quantity?`, `buyer?`, `note?` |
| `resale_list` | List a purchase's resales | `purchaseId` |
| `resale_update` | Partial update of a resale | `purchaseId`, `resaleId` + any `resale_add` field |
| `resale_delete` | Delete a resale | `resaleId` |

Resales track selling a purchase on (fully, or per item via `itemIds`). `amountCents` is the
gross sale price (>= 0, `0` for an item given away); `buyer` records who bought it or the
platform it was sold on; `commissionCents` (marketplace) and `feesCents` (shipping/other) are
deducted to get **net proceeds**. Resales **accumulate**: a purchase's `resaleProceedsCents` is
the sum of net proceeds and is not patchable directly — add/remove resales instead. Net proceeds
drive the **realized** indicators (`realizedMarginCents`, `realizedRoi`) — the actual gain/loss,
versus the *potential* `marginCents`/`roi` which assume a resale at retail price. `soldAt`
defaults to today.

### Subscriptions (recurring purchases)

| Tool | Description | Key arguments |
|---|---|---|
| `subscription_create` | Create a recurring template | `intervalUnit`, `amountCents`, `label`, `brand?`, `platform?`, `broker?`, `category?`, `tags?`, `currency?`, `intervalCount?`, `nextOccurrenceAt?`, `endAt?`, `active?`, … |
| `subscription_list` | List subscriptions + schedule | — |
| `subscription_get` | Get one subscription | `id` |
| `subscription_update` | Partial update (only sent fields change). Empty string clears a reference or an end date | `id` + any create field except `generatePast` |
| `subscription_delete` | Delete (generated purchases kept) | `id` |
| `subscription_generate` | Generate the next occurrence now, even a future one | `id` |
| `subscription_catch_up` | Generate every due occurrence, up to today | `id` |
| `subscription_pause` / `subscription_resume` | Pause or resume; skipped occurrences are not generated | `id`, `date?` |
| `subscription_cancel` | Cancel, which ends the generation | `id`, `date?`, `reason?` |
| `subscription_stats` | Spend, monthly & yearly cost, price history, generated purchases | `id` |
| `subscription_version_list` | List the price/plan versions | `id` |
| `subscription_version_upsert` | Add or edit a price/plan version. `preview` shows the purchases `apply` would rewrite | `id`, `effectiveFrom`, `amountCents`, `intervalUnit`, `versionId?`, `apply?`, `preview?`, … |
| `subscription_version_delete` | Delete a version (never the last one) | `id`, `versionId`, `apply?` |
| `subscription_suggestions` | Recurring purchases not linked to a subscription yet | — |

A subscription is a recurring purchase template. `intervalUnit` ∈ `day`, `week`, `month`, `year`
(× `intervalCount`). The server generates one purchase per due occurrence (checked daily; missed
occurrences are backfilled), advancing `nextOccurrenceAt`; each generated purchase carries
`subscriptionId` and inherits the label, references, category, tags and amount (a single item).

### Notebooks (per-project mini ledgers)

| Tool | Description | Key arguments |
|---|---|---|
| `notebook_list` | Notebooks with sections, totals and budget | — |
| `notebook_get` | One notebook with its entries and totals | `notebook` (name or id) |
| `notebook_create` | Create a notebook | `name`, `description?`, `currency?`, `budgetCents?`, `sections?` |
| `notebook_update` | Partial update. `budgetCents: 0` removes the budget | `notebook`, `name?`, `description?`, `currency?`, `budgetCents?`, `archived?` |
| `notebook_delete` | Delete a notebook, its sections and entries (purchases untouched) | `notebook` |
| `notebook_add_purchase` | File a purchase (whole or some items) | `notebook`, `purchaseId`, `itemIds?`, `section?`, `status?`, `note?` |
| `notebook_add_subscription` | File a subscription: all its charges count, plus its monthly/yearly running cost | `notebook`, `subscriptionId`, `section?`, `status?`, `note?` |
| `notebook_update_entry` | Move an entry / set its status or note | `notebook`, `entryId`, `section?` (`""` = none), `status?`, `note?` |
| `notebook_remove_entry` | Remove an entry (purchase untouched) | `notebook`, `entryId` |

A notebook groups the purchases of one project (e.g. a self-built PC) under its own
sections (CPU, GPU, RAM…; created by name when new). A purchase is filed either whole
or item by item in a given notebook, never both, and always stays in the global list;
`purchase_list` accepts `notebooks` (names or ids) and each purchase lists its
`notebooks`. Each entry has a `status`: `in_use` (current build, default), `replaced`,
`sold` (sold or given away) or `lost` (broken, thrown away); `notebook_get` returns
`current` totals for the parts still in use next to the overall totals. Item amounts include their share of order-level shipping/discounts,
cashback and refunds. To keep item links when editing a purchase's breakdown with
`purchase_patch`, pass each existing item's `id` in `items[]`.

### Wishlists

| Tool | Description | Key arguments |
|---|---|---|
| `wishlist_list` | List the wishlists | — |
| `wishlist_get` | One wishlist with its sections and items | `wishlist` (name or id) |
| `wishlist_create` | Create a private wishlist | `name`, `description?`, `currency?`, `budgetCents?`, `eventDate?` |
| `wishlist_update` | Partial update. `budgetCents: 0` removes the budget | `wishlist` + any create field, `archived?` |
| `wishlist_delete` | Delete a wishlist, its items and reservations | `wishlist` |
| `wishlist_item_add` | Add an item | `wishlist`, `label`, `section?`, `link?`, `note?`, `priceCents?`, `currency?`, `priority?`, `quantity?`, `tags?` |
| `wishlist_item_update` | Partial update of an item | `wishlist`, `itemId` + any add field, `purchased?` |
| `wishlist_item_delete` | Remove an item | `wishlist`, `itemId` |
| `wishlist_item_purchase` | Record the purchase of an item and mark it as bought | `wishlist`, `itemId` |

Sharing a wishlist, its pictures and the reservations of the visitors stay in the app: reservations
are a surprise for the owner. When two wishlists (or notebooks) have the same name, pass the id.

### Documents (attachments)

| Tool | Description | Key arguments |
|---|---|---|
| `attachment_list` | List a purchase's documents | `purchaseId` |
| `attachment_read` | Read bytes (base64) + metadata | `attachmentId` |
| `attachment_upload` | Attach a document, from its bytes or its web address | `purchaseId`, `fileName`, `contentBase64` or `url`, `type?`, `mimeType?` |
| `attachment_delete` | Delete a document | `attachmentId` |

`type` ∈ `invoice`, `payment_proof`, `cashback_proof`, `other` (default `invoice`).

With `url`, the server downloads the file itself. The address must be public: private networks are
refused, redirects included, and so is a web page returned instead of the file (a login, usually).

**Searchable document content:** when a document is uploaded, the server extracts its
text in the background (text-based PDFs via `pdftotext`; scanned PDFs and images via OCR
when enabled server-side). That text feeds the `purchase_list` `query`, so an agent can
find a purchase by a product name, serial number or amount that only appears inside an
invoice — no need to have typed it into a field. Extraction is asynchronous: content
becomes searchable a few seconds after upload.
The per-file size limit is `storage.max_upload_mb` (default 10 MB); files larger
than that are rejected by `attachment_read` — download them over the HTTP API
(`GET /api/v1/user/purchases/{id}/attachments/{attachmentId}`) instead.

---

## 5. Example flow

```jsonc
// 1. Create a purchase with references by name
purchase_create {
  "label": "AirPods Pro", "brand": "Apple", "platform": "Amazon",
  "broker": "iGraal", "category": "tech", "tags": ["gift"],
  "priceCents": 24900, "retailPriceCents": 27900, "cashbackCents": 1200,
  "purchasedAt": "2026-07-03", "status": "paid"
}
// → { "purchase": { "id": "…", "finalCostCents": 23700, "marginCents": 4200, … } }

// 2. Attach the invoice
attachment_upload {
  "purchaseId": "…", "fileName": "invoice.pdf", "type": "invoice",
  "mimeType": "application/pdf", "contentBase64": "JVBERi0x…"
}

// 3. Mark it refunded later
refund_add { "purchaseId": "…", "amountCents": 1200 }
purchase_patch { "id": "…", "status": "refunded" }

// 4. See the totals
purchase_stats { "statuses": ["refunded", "closed"] }
```

---

## 6. Errors & security

- Bad token / revoked / expired → **401** at the HTTP layer.
- Database unavailable while checking the token → **503**: the token may be valid, retry later.
- More than 120 requests per minute with a token, or 600 from an IP address → **429**.
- Tool-level problems (unknown id, invalid status, purchase not found, file too
  large…) are returned as MCP tool errors so the agent can read the message and
  self-correct.
- Tokens are stored only as HMAC hashes; rotate `mcp.token_secret` to invalidate
  every existing token at once.
- All operations are user-scoped: an MCP token can never reach another user's
  purchases or documents.
