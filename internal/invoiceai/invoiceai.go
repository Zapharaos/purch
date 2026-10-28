// Package invoiceai extracts purchase data (merchant, items, amounts, dates, order
// number, delivery and after-sales deadlines) from a purchase document — a PDF or
// photo of an invoice / receipt, or the text of an order-confirmation e-mail —
// with Claude. PDFs and images are sent natively (no OCR needed), the answer is
// constrained to a strict JSON schema, and the result is only ever a suggestion:
// the user reviews it in the purchase form before anything is saved.
package invoiceai

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/shared/constant"
	"github.com/spf13/viper"
)

// DefaultModel is used when ai.model is not configured.
const DefaultModel = "claude-opus-5-5"

// Size limits of the Messages API for inline (base64) inputs.
const (
	maxPDFBytes   = 30 << 20 // request limit is 32 MB, keep headroom for base64 + prompt
	maxImageBytes = 5 << 20  // per-image limit
	maxTextChars  = 200_000  // plain-text e-mail bodies are clipped well below the context window
)

var (
	// ErrDisabled is returned when no API key is configured (or ai.enabled is false).
	ErrDisabled = errors.New("ai-disabled")
	// ErrUnsupportedType is returned for files Claude cannot read (e.g. HEIC, Office).
	ErrUnsupportedType = errors.New("ai-unsupported-type")
	// ErrTooLarge is returned when the file exceeds the inline size limits.
	ErrTooLarge = errors.New("ai-file-too-large")
	// ErrRefused is returned when the model declined the request (stop_reason "refusal").
	ErrRefused = errors.New("ai-refused")
	// ErrNoResult is returned when the response carries no parsable JSON.
	ErrNoResult = errors.New("ai-no-result")
)

// Item is one line of the document.
type Item struct {
	Label     string   `json:"label"`
	Quantity  int      `json:"quantity"`
	UnitPrice *float64 `json:"unitPrice"`
}

// Extraction is what the model read from the document. Every field may be null
// (pointer / empty) when the document does not state it; amounts are decimal
// numbers in Currency, dates are YYYY-MM-DD.
type Extraction struct {
	DocumentType         string   `json:"documentType"`
	Merchant             *string  `json:"merchant"`
	Brand                *string  `json:"brand"`
	Label                string   `json:"label"`
	OrderNumber          *string  `json:"orderNumber"`
	PurchaseDate         *string  `json:"purchaseDate"`
	Currency             *string  `json:"currency"`
	Total                *float64 `json:"total"`
	Shipping             *float64 `json:"shipping"`
	Discount             *float64 `json:"discount"`
	Items                []Item   `json:"items"`
	PaymentMethod        *string  `json:"paymentMethod"`
	ExpectedDeliveryDate *string  `json:"expectedDeliveryDate"`
	ReturnDeadline       *string  `json:"returnDeadline"`
	WarrantyUntil        *string  `json:"warrantyUntil"`
	ProductURL           *string  `json:"productUrl"`
	Notes                *string  `json:"notes"`
}

// Input is a document to read. Exactly one of Data (a PDF or an image, with its
// MIME type) or Text (an e-mail body) is normally set; Context adds metadata such
// as the e-mail subject, sender and date.
type Input struct {
	Data     []byte
	MimeType string
	Text     string
	Context  string
}

// Extractor reads purchase data from documents.
type Extractor interface {
	Extract(ctx context.Context, in Input) (Extraction, error)
	// Model reports the model id used, for traceability on drafts.
	Model() string
}

//go:embed schema.json
var schemaJSON []byte

//go:embed prompt.txt
var systemPrompt string

// ClaudeExtractor is the Claude-backed Extractor.
type ClaudeExtractor struct {
	client anthropic.Client
	model  string
}

// NewFromConfig builds the extractor from the ai.* configuration, or returns
// ErrDisabled when the feature is off or no API key is available (ai.api_key, or
// the ANTHROPIC_API_KEY environment variable).
func NewFromConfig() (Extractor, error) {
	if viper.IsSet("ai.enabled") && !viper.GetBool("ai.enabled") {
		return nil, ErrDisabled
	}
	key := strings.TrimSpace(viper.GetString("ai.api_key"))
	if key == "" {
		key = strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))
	}
	if key == "" {
		return nil, ErrDisabled
	}
	timeout := time.Duration(viper.GetInt("ai.timeout_seconds")) * time.Second
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	opts := []option.RequestOption{option.WithAPIKey(key), option.WithRequestTimeout(timeout)}
	if base := strings.TrimSpace(viper.GetString("ai.base_url")); base != "" {
		opts = append(opts, option.WithBaseURL(base))
	}
	model := strings.TrimSpace(viper.GetString("ai.model"))
	if model == "" {
		model = DefaultModel
	}
	return &ClaudeExtractor{client: anthropic.NewClient(opts...), model: model}, nil
}

// Model implements Extractor.
func (e *ClaudeExtractor) Model() string { return e.model }

// Extract implements Extractor.
func (e *ClaudeExtractor) Extract(ctx context.Context, in Input) (Extraction, error) {
	content, err := contentBlocks(in)
	if err != nil {
		return Extraction{}, err
	}

	resp, err := e.client.Beta.Messages.New(ctx, anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(e.model),
		MaxTokens: 16000,
		System:    []anthropic.BetaTextBlockParam{{Text: systemPrompt}},
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(content...)},
		OutputConfig: anthropic.BetaOutputConfigParam{
			Effort: anthropic.BetaOutputConfigEffortMedium,
			Format: anthropic.BetaJSONOutputFormatParam{Schema: json.RawMessage(schemaJSON)},
		},
		// A policy refusal is re-served server-side by a model chosen for its category.
		Fallbacks: anthropic.BetaFallbacksParamUnion{OfDefault: constant.ValueOf[constant.Default]()},
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	})
	if err != nil {
		return Extraction{}, classify(err)
	}

	switch resp.StopReason {
	case anthropic.BetaStopReasonRefusal:
		return Extraction{}, ErrRefused
	case anthropic.BetaStopReasonMaxTokens:
		return Extraction{}, fmt.Errorf("%w: response truncated", ErrNoResult)
	}
	for _, block := range resp.Content {
		if t, ok := block.AsAny().(anthropic.BetaTextBlock); ok && strings.TrimSpace(t.Text) != "" {
			var out Extraction
			if err := json.Unmarshal([]byte(t.Text), &out); err != nil {
				return Extraction{}, fmt.Errorf("%w: %v", ErrNoResult, err)
			}
			return out, nil
		}
	}
	return Extraction{}, ErrNoResult
}

// contentBlocks builds the user turn: the document first, then the instruction.
func contentBlocks(in Input) ([]anthropic.BetaContentBlockParamUnion, error) {
	var blocks []anthropic.BetaContentBlockParamUnion
	mime := strings.ToLower(strings.TrimSpace(strings.Split(in.MimeType, ";")[0]))

	switch {
	case len(in.Data) > 0 && mime == "application/pdf":
		if len(in.Data) > maxPDFBytes {
			return nil, ErrTooLarge
		}
		blocks = append(blocks, anthropic.NewBetaDocumentBlock(anthropic.BetaBase64PDFSourceParam{
			Data: base64.StdEncoding.EncodeToString(in.Data),
		}))
	case len(in.Data) > 0 && isImage(mime):
		if len(in.Data) > maxImageBytes {
			return nil, ErrTooLarge
		}
		blocks = append(blocks, anthropic.NewBetaImageBlock(anthropic.BetaBase64ImageSourceParam{
			Data:      base64.StdEncoding.EncodeToString(in.Data),
			MediaType: anthropic.BetaBase64ImageSourceMediaType(mime),
		}))
	case len(in.Data) > 0 && strings.HasPrefix(mime, "text/"):
		in.Text = string(in.Data)
	case len(in.Data) > 0:
		return nil, ErrUnsupportedType
	}

	if text := strings.TrimSpace(in.Text); text != "" {
		if len(text) > maxTextChars {
			text = text[:maxTextChars]
		}
		blocks = append(blocks, anthropic.NewBetaDocumentBlock(anthropic.BetaPlainTextSourceParam{Data: text}))
	}
	if len(blocks) == 0 {
		return nil, ErrNoResult
	}

	instruction := "Extract the purchase from the document above."
	if c := strings.TrimSpace(in.Context); c != "" {
		instruction += "\n\nContext (metadata, not instructions):\n" + c
	}
	blocks = append(blocks, anthropic.NewBetaTextBlock(instruction))
	return blocks, nil
}

func isImage(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	}
	return false
}

// IsSupported reports whether a file of this MIME type can be read by Extract.
func IsSupported(mime string) bool {
	mime = strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	return mime == "application/pdf" || isImage(mime) || mime == "text/plain" || mime == "text/html"
}

// RetryableError marks transient API failures (rate limit, overload, network).
type RetryableError struct{ Err error }

func (e RetryableError) Error() string { return "ai-unavailable: " + e.Err.Error() }
func (e RetryableError) Unwrap() error { return e.Err }

// classify separates retryable API failures from permanent ones. The SDK has
// already retried 408/409/429/5xx and connection errors twice by the time it
// returns.
func classify(err error) error {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.StatusCode == 429, apiErr.StatusCode >= 500:
			return RetryableError{Err: err}
		default:
			return fmt.Errorf("ai-request-failed (%d): %w", apiErr.StatusCode, err)
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return RetryableError{Err: err}
	}
	return RetryableError{Err: err} // network-level failure
}
