package invoiceai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

// fakeAnthropic answers POST /v1/messages with the given stop reason and text,
// recording the request for assertions.
func fakeAnthropic(t *testing.T, stopReason, text string) (*httptest.Server, *map[string]any, *http.Header) {
	t.Helper()
	var body map[string]any
	var hdr http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		hdr = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_test", "type": "message", "role": "assistant", "model": "claude-opus-5-5",
			"stop_reason": stopReason, "stop_sequence": nil,
			"content": []map[string]any{{"type": "text", "text": text}},
			"usage":   map[string]any{"input_tokens": 10, "output_tokens": 10},
		})
	}))
	t.Cleanup(srv.Close)
	return srv, &body, &hdr
}

func newTestExtractor(t *testing.T, baseURL string) Extractor {
	t.Helper()
	viper.Reset()
	viper.Set("ai.api_key", "test-key")
	viper.Set("ai.base_url", baseURL)
	viper.Set("ai.timeout_seconds", 10)
	t.Cleanup(viper.Reset)
	ex, err := NewFromConfig()
	if err != nil {
		t.Fatalf("NewFromConfig: %v", err)
	}
	return ex
}

func TestExtractPDFRequestAndParse(t *testing.T) {
	answer := `{"documentType":"invoice","merchant":"Fnac","brand":"Sony","label":"Casque WH-1000XM5",
		"orderNumber":"FNAC-123","purchaseDate":"2026-10-20","currency":"EUR","total":279.0,"shipping":null,
		"discount":null,"items":[{"label":"Casque WH-1000XM5","quantity":1,"unitPrice":279.0}],"paymentMethod":"Visa",
		"expectedDeliveryDate":null,"returnDeadline":null,"warrantyUntil":"2028-10-20","productUrl":null,"notes":null}`
	srv, body, hdr := fakeAnthropic(t, "end_turn", answer)
	ex := newTestExtractor(t, srv.URL)

	x, err := ex.Extract(context.Background(), Input{Data: []byte("%PDF-1.4 fake"), MimeType: "application/pdf", Context: "File name: facture.pdf"})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if x.Label != "Casque WH-1000XM5" || x.Total == nil || *x.Total != 279 || x.WarrantyUntil == nil || *x.WarrantyUntil != "2028-10-20" {
		t.Errorf("unexpected extraction %+v", x)
	}

	req := *body
	if req["model"] != DefaultModel {
		t.Errorf("model = %v, want %s", req["model"], DefaultModel)
	}
	if req["fallbacks"] != "default" {
		t.Errorf("fallbacks = %v, want \"default\"", req["fallbacks"])
	}
	if !strings.Contains(hdr.Get("anthropic-beta"), "server-side-fallback-2026-07-01") {
		t.Errorf("anthropic-beta = %q", hdr.Get("anthropic-beta"))
	}
	oc, _ := req["output_config"].(map[string]any)
	format, _ := oc["format"].(map[string]any)
	if oc["effort"] != "medium" || format["type"] != "json_schema" || format["schema"] == nil {
		t.Errorf("output_config = %v", oc)
	}
	if _, ok := req["thinking"]; ok {
		t.Error("thinking must not be sent (always on for this model)")
	}
	msgs, _ := req["messages"].([]any)
	content := msgs[0].(map[string]any)["content"].([]any)
	first := content[0].(map[string]any)
	last := content[len(content)-1].(map[string]any)
	if first["type"] != "document" || first["source"].(map[string]any)["media_type"] != "application/pdf" {
		t.Errorf("first block = %v, want the PDF document", first)
	}
	if last["type"] != "text" || !strings.Contains(last["text"].(string), "facture.pdf") {
		t.Errorf("last block = %v, want the instruction with context", last)
	}
}

func TestExtractRefusalAndUnsupported(t *testing.T) {
	srv, _, _ := fakeAnthropic(t, "refusal", "")
	ex := newTestExtractor(t, srv.URL)
	if _, err := ex.Extract(context.Background(), Input{Data: []byte("img"), MimeType: "image/png"}); !errors.Is(err, ErrRefused) {
		t.Errorf("refusal: err = %v, want ErrRefused", err)
	}
	if _, err := ex.Extract(context.Background(), Input{Data: []byte("x"), MimeType: "image/heic"}); !errors.Is(err, ErrUnsupportedType) {
		t.Errorf("heic: err = %v, want ErrUnsupportedType", err)
	}
}

func TestDisabledWithoutKey(t *testing.T) {
	viper.Reset()
	t.Setenv("ANTHROPIC_API_KEY", "")
	if _, err := NewFromConfig(); !errors.Is(err, ErrDisabled) {
		t.Errorf("err = %v, want ErrDisabled", err)
	}
}

func TestSchemaIsStrict(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal(schemaJSON, &schema); err != nil {
		t.Fatalf("schema.json: %v", err)
	}
	props := schema["properties"].(map[string]any)
	req := schema["required"].([]any)
	if schema["additionalProperties"] != false || len(req) != len(props) {
		t.Errorf("schema must list every property as required with additionalProperties=false (%d required, %d properties)", len(req), len(props))
	}
}
