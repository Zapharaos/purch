package sso

import (
	"errors"
	"slices"
	"strings"

	"github.com/Zapharaos/purch-backend/internal/auth/roles"
)

// ErrRolesUnreadable: the role claim is there, but not as a list of names. It is not "no roles":
// going on would remove the managed ones.
var ErrRolesUnreadable = errors.New("sso-roles-unreadable")

// configured reports whether a login depends on the provider roles.
func (rr RoleRules) configured() bool {
	return len(rr.AllowedRoles) > 0 || len(rr.AdminRoles) > 0 || len(rr.RoleMapping) > 0
}

// Allows reports whether the provider roles may log in.
func (rr RoleRules) Allows(roles []string) bool {
	return len(rr.AllowedRoles) == 0 || hasAny(roles, rr.AllowedRoles)
}

// Map returns the names of the Purch roles driven by the provider (managed), and those the
// user must have among them (granted).
func (rr RoleRules) Map(held []string) (managed, granted []string) {
	if len(rr.AdminRoles) > 0 {
		managed = append(managed, roles.SuperAdmin)
		if hasAny(held, rr.AdminRoles) {
			granted = append(granted, roles.SuperAdmin)
		}
	}
	for _, line := range rr.RoleMapping {
		from, to := splitMapping(line)
		if !slices.Contains(managed, to) {
			managed = append(managed, to)
		}
		if slices.Contains(held, from) && !slices.Contains(granted, to) {
			granted = append(granted, to)
		}
	}
	return managed, granted
}

// splitMapping reads "provider role:Purch role". The last colon separates them: provider
// roles may be URNs.
func splitMapping(line string) (from, to string) {
	i := strings.LastIndexByte(line, ':')
	if i < 0 {
		return "", ""
	}
	return strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
}

// claimRoles reads the roles at a claim path ("groups", "realm_access.roles", "\." for a
// literal dot): a list of strings or a comma-separated string. It returns nil when the claim is
// absent, ErrRolesUnreadable when it has another form.
func claimRoles(claims map[string]any, path string) ([]string, error) {
	if path == "" {
		path = "groups"
	}
	const escapedDot = "\x00"
	var value any = claims
	for key := range strings.SplitSeq(strings.ReplaceAll(path, `\.`, escapedDot), ".") {
		if value == nil {
			return nil, nil
		}
		object, ok := value.(map[string]any)
		if !ok {
			return nil, ErrRolesUnreadable
		}
		value = object[strings.ReplaceAll(key, escapedDot, ".")]
	}

	switch v := value.(type) {
	case nil:
		return nil, nil
	case []any:
		names := []string{}
		for _, item := range v {
			name, ok := item.(string)
			if !ok {
				return nil, ErrRolesUnreadable
			}
			names = append(names, name)
		}
		return names, nil
	case string:
		return cleanList(strings.Split(v, ",")), nil
	}
	return nil, ErrRolesUnreadable
}

func hasAny(list, values []string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return slices.Contains(list, v) })
}
