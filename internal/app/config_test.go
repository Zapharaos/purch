package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestInsecureProductionSettings(t *testing.T) {
	// Values built at runtime: what matters is their length, not their content.
	signing := strings.Repeat("k", 40)
	credential := strings.Repeat("c", minCredentialLength)
	tooShort := strings.Repeat("c", minCredentialLength-1)

	jwtKey, mcpKey := "auth.jwt_signing_key", "mcp.token_secret"
	adminKey, dbKey, createAdmin := "auth.superuser.password", "postgres.password", "auth.superuser.create_on_startup"

	cases := []struct {
		name string
		set  map[string]any
		want []string
	}{
		{
			name: "development placeholders and nothing set",
			set:  map[string]any{jwtKey: devDefaults[jwtKey], mcpKey: devDefaults[mcpKey], createAdmin: true},
			want: []string{jwtKey, adminKey, mcpKey, dbKey},
		},
		{
			name: "long enough values",
			set:  map[string]any{jwtKey: signing, mcpKey: signing, createAdmin: true, adminKey: credential, dbKey: credential},
			want: nil,
		},
		{
			name: "superuser not created: its password is not checked",
			set:  map[string]any{jwtKey: signing, mcpKey: signing, createAdmin: false, adminKey: tooShort, dbKey: credential},
			want: nil,
		},
		{
			name: "short values",
			set:  map[string]any{jwtKey: signing, mcpKey: tooShort, createAdmin: true, adminKey: tooShort, dbKey: tooShort},
			want: []string{adminKey, mcpKey, dbKey},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			viper.Reset()
			t.Cleanup(viper.Reset)
			for k, v := range tc.set {
				viper.Set(k, v)
			}
			if got := insecureProductionSettings(); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
