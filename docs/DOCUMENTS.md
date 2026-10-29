# Documents — automatic reading, inbound e-mail, OCR

Purch turns invoices, receipts and order confirmations into purchases:

1. The user **drops a PDF or a photo** on the Documents page, or **forwards the
   order e-mail** to a personal address.
2. A **draft** is created and read in the background by Claude (Anthropic API),
   which extracts merchant, brand, label, order number, date, currency, total,
   items, payment method, delivery, return and warranty dates.
3. "Create the purchase" opens the purchase form **pre-filled** with that
   suggestion. The user checks it and saves: the document is attached to the new
   purchase as its invoice and the draft is closed.

Every attached document is also text-indexed (`pdftotext`, OCR fallback) for the
full-text search of the Documents library.

Each feature degrades gracefully: without an API key drafts are kept and filled in
by hand; without IMAP the forwarding address is hidden; without Tesseract scanned
documents are simply not searchable.

---

## 1. Automatic reading (Claude)

```yaml
ai:
  enabled: true
  api_key: ""                 # or PURCH_AI_API_KEY, or ANTHROPIC_API_KEY
  model: "claude-opus-5-5"
  base_url: ""                # optional proxy / gateway
  timeout_seconds: 180
  workers: 2                  # documents read concurrently
```

Minimal setup: set `ANTHROPIC_API_KEY` (or `PURCH_AI_API_KEY`) in the backend's
environment and restart. The log line `documents: automatic reading enabled`
confirms it; `automatic reading disabled` means no key was found.

What to know:

- **Data sent to Anthropic**: the document file (PDF ≤ 30 MB, image ≤ 5 MB:
  JPEG, PNG, WebP, GIF) and, for e-mails, the message text. Mention it in your
  privacy notice if the instance has other users.
- **Server-side fallback** is enabled: if the model declines to read a document,
  the API retries it on a fallback model instead of returning a refusal.
- The answer is constrained by a strict JSON schema
  (`internal/invoiceai/schema.json`); the system prompt is
  `internal/invoiceai/prompt.txt`. The model output is then validated
  (`internal/documents/suggestion.go`): invalid dates, currencies or links are
  dropped, and item lines are only imported when there are several and they add
  up exactly to the total (otherwise they are listed in the note).
- Errors are shown on the draft with a code: `ai-disabled`, `ai-unavailable`
  (retryable: "Read again"), `ai-refused`, `ai-file-too-large`,
  `ai-unsupported-type`, `ai-no-result`, `ai-failed`.
- Drafts left in "processing" by a restart are re-queued on startup.

## 2. Inbound e-mail

Each user gets a personal address built from `mail_inbox.address` by replacing
`{token}` with a secret 32-hex token, e.g. `factures+3f9c…@example.com`. All
those addresses must land in **one mailbox** that Purch polls over IMAP.

```yaml
mail_inbox:
  enabled: true
  address: "factures+{token}@example.com"
  poll_seconds: 60
  imap:
    host: "imap.example.com"
    port: 993
    security: "tls"           # tls | starttls | none
    username: "factures@example.com"
    password: ""              # PURCH_MAIL_INBOX_IMAP_PASSWORD
    mailbox: "INBOX"
    processed_mailbox: ""     # optional, must exist
```

Requirements on the mail side:

- The provider must deliver `factures+anything@…` to `factures@…`
  (**sub-addressing**: Gmail, Fastmail, Proton, Migadu, Postfix
  `recipient_delimiter = +`, …) or use a catch-all.
- The token is looked up in `Delivered-To`, `X-Original-To`, `To`, `Cc` and
  `Envelope-To`, `X-Forwarded-To` headers, so plain forwarding works.
- Use a dedicated mailbox: every **unread** message is processed, then marked
  Seen (and moved to `processed_mailbox` when set). Messages without a known
  token are marked Seen and ignored.

Each PDF / image attachment becomes one draft (with the e-mail text as context);
an e-mail without attachment becomes one draft from its body (HTML converted to
text, forwarded messages included). The user gets a "Document received"
notification as soon as the draft has been read.

Users can **change their address** from the Documents page (the old token stops
working immediately).

Local testing with GreenMail (no auth, IMAP 3143 / SMTP 3025):

```bash
docker run -d --name purch-dev-mail -p 3025:3025 -p 3143:3143 \
  -e GREENMAIL_OPTS="-Dgreenmail.setup.test.all -Dgreenmail.hostname=0.0.0.0 -Dgreenmail.auth.disabled" \
  greenmail/standalone:2.1.3

PURCH_MAIL_INBOX_ENABLED=true PURCH_MAIL_INBOX_ADDRESS='factures+{token}@localhost' \
PURCH_MAIL_INBOX_POLL_SECONDS=5 PURCH_MAIL_INBOX_IMAP_HOST=localhost \
PURCH_MAIL_INBOX_IMAP_PORT=3143 PURCH_MAIL_INBOX_IMAP_SECURITY=none \
PURCH_MAIL_INBOX_IMAP_USERNAME=factures@localhost PURCH_MAIL_INBOX_IMAP_PASSWORD=x \
go run .
```

Then send a message to `factures@localhost` (SMTP `localhost:3025`) whose `To:`
header is the address shown on the Documents page.

## 3. Text extraction and OCR

```yaml
documents:
  extract_text: true
  pdftotext_path: "pdftotext"
  ocr:
    enabled: true             # default
    languages: "fra+eng"
    timeout_seconds: 120
```

- Text PDFs use `pdftotext` (poppler-utils).
- Scanned PDFs and photos use Tesseract (`tesseract` + `pdftoppm`). The Docker
  image bundles them; check the language data with `tesseract --list-langs` if
  you change `languages`.
- When a binary is missing (typical on a dev machine) OCR is skipped with one
  warning at startup; those documents are only findable by name.

## HTTP surface

```
GET    /api/v1/user/documents                 # library: ?q= &type= &limit= &offset=
GET    /api/v1/user/drafts                    # ?status=open|done|all (+ aiEnabled)
POST   /api/v1/user/drafts                    # multipart "file"
GET    /api/v1/user/drafts/{id}
DELETE /api/v1/user/drafts/{id}
GET    /api/v1/user/drafts/{id}/file
POST   /api/v1/user/drafts/{id}/retry
POST   /api/v1/user/drafts/{id}/complete      # {purchaseId}: attach + close
GET    /api/v1/user/me/inbox                  # forwarding address
POST   /api/v1/user/me/inbox/rotate
```
