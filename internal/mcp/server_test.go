package mcp

import "testing"

// TestNewHandlerRegistersTools ensures every tool's input/output schema can be
// inferred by the SDK. AddTool panics on an unsupported type, so simply building
// the handler exercises schema inference for all registered tools.
func TestNewHandlerRegistersTools(t *testing.T) {
	if NewHandler() == nil {
		t.Fatal("NewHandler returned nil")
	}
}
