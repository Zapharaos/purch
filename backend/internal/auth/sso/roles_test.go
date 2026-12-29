package sso

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestClaimRoles(t *testing.T) {
	var claims map[string]any
	_ = json.Unmarshal([]byte(`{"groups":["a",1,"b"],"csv":"a, b","realm":{"roles":["c"]},"https://x.io/roles":["d"]}`), &claims)
	for path, want := range map[string][]string{
		"": {"a", "b"}, "csv": {"a", "b"}, "realm.roles": {"c"}, `https://x\.io/roles`: {"d"}, "groups.x": nil, "missing": nil,
	} {
		if got := claimRoles(claims, path); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v, want %v", path, got, want)
		}
	}
}

func TestMapRoles(t *testing.T) {
	rules := RoleRules{AdminRoles: []string{"boss"}, RoleMapping: []string{"urn:x:cook: chef", "staff:user"}}
	managed, granted := rules.Map([]string{"urn:x:cook"})
	if !reflect.DeepEqual(managed, []string{"super_admin", "chef", "user"}) || !reflect.DeepEqual(granted, []string{"chef"}) {
		t.Errorf("managed=%v granted=%v", managed, granted)
	}
	if managed, _ := (RoleRules{}).Map([]string{"boss"}); managed != nil {
		t.Errorf("no rule, yet %v is managed", managed)
	}
}

func TestMergeUserInfo(t *testing.T) {
	claims := map[string]any{"sub": "1", "email": "a@x"}
	mergeUserInfo(claims, map[string]any{"sub": "2", "email_verified": true})
	mergeUserInfo(claims, map[string]any{"sub": "1", "email": "b@x", "email_verified": true, "groups": "g"})
	if !reflect.DeepEqual(claims, map[string]any{"sub": "1", "email": "a@x", "groups": "g"}) {
		t.Errorf("claims=%v", claims)
	}
}
