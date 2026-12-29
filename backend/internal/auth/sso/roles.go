package sso

import (
	"slices"
	"strings"
)

// superAdminRole is the Purch role given by RoleRules.AdminRoles.
const superAdminRole = "super_admin"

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
func (rr RoleRules) Map(roles []string) (managed, granted []string) {
	if len(rr.AdminRoles) > 0 {
		managed = append(managed, superAdminRole)
		if hasAny(roles, rr.AdminRoles) {
			granted = append(granted, superAdminRole)
		}
	}
	for _, line := range rr.RoleMapping {
		from, to := splitMapping(line)
		if !slices.Contains(managed, to) {
			managed = append(managed, to)
		}
		if slices.Contains(roles, from) && !slices.Contains(granted, to) {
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
// literal dot): a list of strings or a comma-separated string.
func claimRoles(claims map[string]any, path string) []string {
	if path == "" {
		path = "groups"
	}
	const escapedDot = "\x00"
	var value any = claims
	for key := range strings.SplitSeq(strings.ReplaceAll(path, `\.`, escapedDot), ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[strings.ReplaceAll(key, escapedDot, ".")]
	}

	switch v := value.(type) {
	case []any:
		roles := []string{}
		for _, item := range v {
			if role, ok := item.(string); ok {
				roles = append(roles, role)
			}
		}
		return roles
	case string:
		return cleanList(strings.Split(v, ","))
	}
	return nil
}

func hasAny(list, values []string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return slices.Contains(list, v) })
}
