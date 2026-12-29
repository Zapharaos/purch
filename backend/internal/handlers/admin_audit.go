package handlers

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/auth/events"
	"github.com/Zapharaos/purch-backend/internal/auth/mcptokens"
	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/google/uuid"
)

// auditPermission gates every security-audit read endpoint.
const auditPermission = "admin.audit.read"

// parseAuditTime parses an optional date bound, accepting either a full RFC3339
// timestamp or a plain YYYY-MM-DD date. Empty input yields (nil, nil).
func parseAuditTime(raw string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return &t, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return &t, nil
	}
	return nil, fmt.Errorf("invalid date (use RFC3339 or YYYY-MM-DD): %s", raw)
}

// parsePageParams reads the common "page" and "pageSize" query parameters. Zero
// values are left as-is (the repository applies its own defaults).
func parsePageParams(r *http.Request) (page, pageSize int) {
	q := r.URL.Query()
	if v, err := strconv.Atoi(q.Get("page")); err == nil {
		page = v
	}
	if v, err := strconv.Atoi(q.Get("pageSize")); err == nil {
		pageSize = v
	}
	return page, pageSize
}

// splitCSV splits a comma-separated query value, trimming blanks.
func splitCSV(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ListSuspiciousLoginsAdmin godoc
//
//	@ID				ListSuspiciousLoginsAdmin
//	@Summary		List suspicious logins (admin)
//	@Description	Returns a paginated, date-filterable list of suspicious login events (country change detected at login) across all users, joined to the flagged accounts. (Permission: <b>admin.audit.read</b>)
//	@Tags			Security, Audit
//	@Produce		json
//	@Security		Bearer
//	@Param			from		query		string	false	"inclusive lower bound (RFC3339 or YYYY-MM-DD)"
//	@Param			to			query		string	false	"inclusive upper bound (RFC3339 or YYYY-MM-DD)"
//	@Param			page		query		integer	false	"1-based page number"
//	@Param			pageSize	query		integer	false	"page size"
//	@Success		200	{object}	events.SuspiciousLoginPage	"page of suspicious logins"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/audit/suspicious-logins [get]
func ListSuspiciousLoginsAdmin(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, auditPermission) {
		return
	}

	from, err := parseAuditTime(r.URL.Query().Get("from"))
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}
	to, err := parseAuditTime(r.URL.Query().Get("to"))
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}
	page, pageSize := parsePageParams(r)

	result, err := events.R().ListSuspiciousLogins(events.SuspiciousLoginFilter{
		From: from, To: to, Page: page, PageSize: pageSize,
	})
	if err != nil {
		render.Error(w, r, err, "List suspicious logins")
		return
	}
	render.JSON(w, r, result)
}

// ListAuthEventsAdmin godoc
//
//	@ID				ListAuthEventsAdmin
//	@Summary		List the audit trail (admin)
//	@Description	Returns a paginated, filterable list of the logins, account changes and administration changes of every user. The content of the requests is never recorded. (Permission: <b>admin.audit.read</b>)
//	@Tags			Security, Audit
//	@Produce		json
//	@Security		Bearer
//	@Param			userId		query		string	false	"only what this user did and what was done to their account"	format(uuid)
//	@Param			types		query		string	false	"comma-separated event types (events.EventType)"
//	@Param			status		query		string	false	"result of the action"	Enums(success, failure)
//	@Param			search		query		string	false	"part of the email of a user, or an exact email, IP address or resource id"
//	@Param			from		query		string	false	"inclusive lower bound (RFC3339 or YYYY-MM-DD)"
//	@Param			to			query		string	false	"inclusive upper bound (RFC3339 or YYYY-MM-DD)"
//	@Param			page		query		integer	false	"1-based page number"
//	@Param			pageSize	query		integer	false	"page size"
//	@Success		200	{object}	events.AuthEventPage	"page of auth events"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Unauthorized"
//	@Failure		403	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/audit/events [get]
func ListAuthEventsAdmin(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, auditPermission) {
		return
	}

	q := r.URL.Query()
	var userID *uuid.UUID
	if raw := q.Get("userId"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			render.BadRequest(w, r, fmt.Errorf("invalid userId"))
			return
		}
		userID = &id
	}

	from, err := parseAuditTime(q.Get("from"))
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}
	to, err := parseAuditTime(q.Get("to"))
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}
	page, pageSize := parsePageParams(r)

	var types []events.EventType
	for _, t := range splitCSV(q.Get("types")) {
		types = append(types, events.EventType(t))
	}

	result, err := events.R().ListAuthEvents(events.AuthEventFilter{
		UserID: userID, Status: q.Get("status"), Search: strings.TrimSpace(q.Get("search")),
		Types: types, From: from, To: to, Page: page, PageSize: pageSize,
	})
	if err != nil {
		render.Error(w, r, err, "List auth events")
		return
	}
	render.JSON(w, r, result)
}

// GetLoginCountryStatsAdmin godoc
//
//	@ID				GetLoginCountryStatsAdmin
//	@Summary		Login statistics by country (admin)
//	@Description	Aggregates successful and suspicious login counts by country. Omit userId for a global view, or pass it to scope to a single user. (Permission: <b>admin.audit.read</b>)
//	@Tags			Security, Audit
//	@Produce		json
//	@Security		Bearer
//	@Param			userId	query		string	false	"scope to a single user (global if omitted)"	format(uuid)
//	@Success		200	{array}		events.LoginCountryStats	"per-country login stats"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/audit/logins-by-country [get]
func GetLoginCountryStatsAdmin(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, auditPermission) {
		return
	}

	var userID *uuid.UUID
	if raw := r.URL.Query().Get("userId"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			render.BadRequest(w, r, fmt.Errorf("invalid userId"))
			return
		}
		userID = &id
	}

	stats, err := events.R().CountLoginsByCountry(userID)
	if err != nil {
		render.Error(w, r, err, "Login country stats")
		return
	}
	render.JSON(w, r, stats)
}

// ListAssistantChangesAdmin godoc
//
//	@ID				ListAssistantChangesAdmin
//	@Summary		List the changes made by AI assistants (admin)
//	@Description	Returns a paginated, filterable list of the changes AI assistants made with the MCP tokens of every user. Neither what they read nor what they sent is recorded. (Permission: <b>admin.audit.read</b>)
//	@Tags			Security, Audit
//	@Produce		json
//	@Security		Bearer
//	@Param			search		query		string	false	"part of the user email, the token name or the tool, or an exact resource id"
//	@Param			from		query		string	false	"inclusive lower bound (RFC3339 or YYYY-MM-DD)"
//	@Param			to			query		string	false	"inclusive upper bound (RFC3339 or YYYY-MM-DD)"
//	@Param			page		query		integer	false	"1-based page number"
//	@Param			pageSize	query		integer	false	"page size"
//	@Success		200	{object}	mcptokens.ActionPage	"page of changes"
//	@Failure		400	{object}	render.ErrorResponse	"Bad Request"
//	@Failure		401	{string}	string					"Permission denied"
//	@Failure		500	{object}	render.ErrorResponse	"Internal Server Error"
//	@Router			/api/v1/admin/security/audit/assistant-changes [get]
func ListAssistantChangesAdmin(w http.ResponseWriter, r *http.Request) {
	if !CheckPermission(w, r, auditPermission) {
		return
	}

	q := r.URL.Query()
	from, err := parseAuditTime(q.Get("from"))
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}
	to, err := parseAuditTime(q.Get("to"))
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}
	page, pageSize := parsePageParams(r)

	result, err := mcptokens.R().ListAllActions(mcptokens.ActionFilter{
		Search: strings.TrimSpace(q.Get("search")), From: from, To: to, Page: page, PageSize: pageSize,
	})
	if err != nil {
		render.Error(w, r, err, "List assistant changes")
		return
	}
	render.JSON(w, r, result)
}
