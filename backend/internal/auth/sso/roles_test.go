package sso

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestClaimRoles(t *testing.T) {
	var claims map[string]any
	_ = json.Unmarshal([]byte(`{"groups":["a","b"],"object":{"a":true},"mixed":["a",1],"null":null,"csv":"a, b","realm":{"roles":["c"]},"https://x.io/roles":["d"]}`), &claims)
	for path, want := range map[string][]string{
		"": {"a", "b"}, "csv": {"a", "b"}, "realm.roles": {"c"}, `https://x\.io/roles`: {"d"}, "null": nil, "null.x": nil, "missing": nil, "realm.x": nil,
	} {
		if got, err := claimRoles(claims, path); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v %v, want %v", path, got, err, want)
		}
	}
	for _, path := range []string{"object", "mixed", "groups.x"} {
		if got, err := claimRoles(claims, path); !errors.Is(err, ErrRolesUnreadable) {
			t.Errorf("%q: %v %v, want unreadable", path, got, err)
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

	claims = map[string]any{"sub": "1", "email_verified": true}
	mergeUserInfo(claims, map[string]any{"sub": "1", "email": "b@x", "email_verified": false})
	if claims["email_verified"] != false {
		t.Error("email_verified of the ID token kept for the email of the userinfo")
	}
}
