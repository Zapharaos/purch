package mcp

import (
	"context"
	"reflect"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/google/uuid"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"
)

// audited adds every call of a tool to the history of the token: which tool, on what and
// whether it worked. Never what was sent.
func audited[In, Out any](tool string, h mcpsdk.ToolHandlerFor[In, Out]) mcpsdk.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, req *mcpsdk.CallToolRequest, in In) (*mcpsdk.CallToolResult, Out, error) {
		res, out, err := h(ctx, req, in)
		if token, ok := ctx.Value(tokenKey{}).(mcptokens.MCPToken); ok {
			action := mcptokens.Action{Tool: tool, ResourceID: resourceID(tool, in, out), Failed: err != nil}
			// The change is made: failing here would only make the agent do it again.
			if err := mcptokens.R().RecordAction(token.ID, action); err != nil {
				zap.L().Error("mcp: change not recorded", zap.String("tool", tool), zap.Error(err))
			}
		}
		return res, out, err
	}
}

// resourceID returns the id of what a tool acted on: in its answer when the tool created it, in
// its input otherwise, the most precise first. Nil when there is none, or when the agent sent
// something that is not an id.
func resourceID(tool string, in, out any) *uuid.UUID {
	input := reflect.ValueOf(in)
	var answer reflect.Value
	if v := reflect.ValueOf(out).Field(0); v.Kind() == reflect.Struct {
		answer = v.FieldByName("ID") // e.g. refundOutput.Refund.ID
	}
	var candidates []reflect.Value
	for _, suffix := range []string{"_create", "_add", "_upload"} {
		if strings.HasSuffix(tool, suffix) {
			candidates = append(candidates, answer)
		}
	}
	for _, field := range []string{"VersionID", "EntryID", "AttachmentID", "RefundID", "DebtID", "ResaleID", "ItemID", "ID", "Notebook", "Wishlist"} {
		candidates = append(candidates, input.FieldByName(field))
	}
	// The answer when a list was given by name, the purchase when adding something to it failed.
	candidates = append(candidates, answer, input.FieldByName("PurchaseID"))
	for _, v := range candidates {
		if v.IsValid() && v.Kind() == reflect.String {
			if id, err := uuid.Parse(v.String()); err == nil {
				return &id
			}
		}
	}
	return nil
}
