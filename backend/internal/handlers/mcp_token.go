package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Zapharaos/purch-backend/internal/audit"
	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

type createMCPTokenRequest struct {
	Name        string `json:"name"`
	ExpiresDays *int   `json:"expiresDays"`
	// ReadOnly restricts the token to the tools that change nothing.
	ReadOnly bool `json:"readOnly"`
}

// createMCPTokenResponse carries the plaintext token, which is shown exactly once.
type createMCPTokenResponse struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	ReadOnly  bool       `json:"readOnly"`
	Token     string     `json:"token"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
}

// CreateMCPToken godoc
//
//	@ID				CreateMCPToken
//	@Summary		Create an MCP token
//	@Description	Creates a personal access token for the MCP endpoint. The plaintext token is returned once and cannot be retrieved later.
//	@Tags			MCP
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			request	body		createMCPTokenRequest	true	"token name, optional expiry (days) and read-only restriction"
//	@Success		200		{object}	createMCPTokenResponse	"created token (plaintext shown once)"
//	@Failure		400		{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401		{string}	string					"Unauthorized"
//	@Failure		500		{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/mcp/tokens [post]
func CreateMCPToken(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	var req createMCPTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		render.BadRequest(w, r, nil)
		return
	}

	name := req.Name
	if name == "" {
		name = viper.GetString("mcp.default_token_name")
		if name == "" {
			name = "MCP Token"
		}
	}

	expiresAt := resolveTokenExpiry(req.ExpiresDays)

	plaintext := mcptokens.NewPlaintextToken()
	token := mcptokens.MCPToken{
		ID:        uuid.New(),
		UserID:    userID,
		Name:      name,
		ReadOnly:  req.ReadOnly,
		TokenHash: mcptokens.HashToken(plaintext),
		CreatedAt: utils.GetNowTZ(),
		ExpiresAt: expiresAt,
	}

	if err := mcptokens.R().Create(token); err != nil {
		zap.L().Error("CreateMCPToken", zap.Error(err))
		render.Error(w, r, err, "Create MCP token")
		return
	}

	audit.SetResource(r, token.ID)
	render.JSON(w, r, createMCPTokenResponse{
		ID:        token.ID,
		Name:      token.Name,
		ReadOnly:  token.ReadOnly,
		Token:     plaintext,
		ExpiresAt: token.ExpiresAt,
		CreatedAt: token.CreatedAt,
	})
}

// resolveTokenExpiry computes the absolute expiry from the requested days, applying
// the mcp.default_expiry_days default and clamping to mcp.max_expiry_days. A result
// of nil means the token never expires (days <= 0).
func resolveTokenExpiry(requestedDays *int) *time.Time {
	days := viper.GetInt("mcp.default_expiry_days")
	if requestedDays != nil {
		days = *requestedDays
	}
	if days < 0 {
		days = 0
	}
	if maxDays := viper.GetInt("mcp.max_expiry_days"); maxDays > 0 && days > maxDays {
		days = maxDays
	}
	if days == 0 {
		return nil
	}
	t := utils.GetNowTZ().AddDate(0, 0, days)
	return &t
}

// ListMCPTokens godoc
//
//	@ID				ListMCPTokens
//	@Summary		List MCP tokens
//	@Description	Lists the authenticated user's MCP tokens (metadata only; the plaintext is never returned).
//	@Tags			MCP
//	@Produce		json
//	@Security		Bearer
//	@Success		200	{array}		mcptokens.MCPToken		"tokens"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/mcp/tokens [get]
func ListMCPTokens(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	tokens, err := mcptokens.R().ListByUser(userID)
	if err != nil {
		render.Error(w, r, err, "List MCP tokens")
		return
	}
	render.JSON(w, r, tokens)
}

// ListMCPTokenActivity godoc
//
//	@ID				ListMCPTokenActivity
//	@Summary		List the last changes made with an MCP token
//	@Description	Lists the last 50 changes made with one of the authenticated user's MCP tokens, newest first. What the assistant only read is not recorded.
//	@Tags			MCP
//	@Produce		json
//	@Security		Bearer
//	@Param			id	path		string	true	"token id"	format(uuid)
//	@Success		200	{array}		mcptokens.Action		"changes, empty for the token of someone else"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/mcp/tokens/{id}/activity [get]
func ListMCPTokenActivity(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	actions, err := mcptokens.R().ListActions(userID, id, 50)
	if err != nil {
		render.Error(w, r, err, "List MCP token activity")
		return
	}
	render.JSON(w, r, actions)
}

// RevokeMCPToken godoc
//
//	@ID				RevokeMCPToken
//	@Summary		Revoke an MCP token
//	@Description	Revokes one of the authenticated user's MCP tokens. The token can no longer authenticate the MCP endpoint.
//	@Tags			MCP
//	@Security		Bearer
//	@Param			id	path	string	true	"token id"	format(uuid)
//	@Success		204
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		404	{string}	string					"Not Found"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/user/mcp/tokens/{id} [delete]
func RevokeMCPToken(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	if err := mcptokens.R().Revoke(userID, id); err != nil {
		if errors.Is(err, mcptokens.ErrTokenNotFound) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.Error(w, r, err, "Revoke MCP token")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
