package app

import (
	"reflect"
	"testing"

	"github.com/spf13/viper"
)

func TestInsecureProductionSettings(t *testing.T) {
	strong := "a-long-random-secret-of-at-least-32-characters"
	cases := []struct {
		name string
		set  map[string]any
		want []string
	}{
		{
			name: "development defaults",
			set: map[string]any{
				"auth.jwt_signing_key":             "dev-auth-key-CHANGE-THIS-IN-PRODUCTION",
				"mcp.token_secret":                 "dev-mcp-key-CHANGE-THIS-IN-PRODUCTION",
				"auth.superuser.create_on_startup": true,
				"auth.superuser.password":          "admin",
				"postgres.password":                "postgres",
			},
			want: []string{"auth.jwt_signing_key", "auth.superuser.password", "mcp.token_secret", "postgres.password"},
		},
		{
			name: "strong values",
			set: map[string]any{
				"auth.jwt_signing_key":             strong,
				"mcp.token_secret":                 strong,
				"auth.superuser.create_on_startup": true,
				"auth.superuser.password":          "correct-horse-battery",
				"postgres.password":                "another-long-password",
			},
			want: nil,
		},
		{
			name: "superuser not created: its password is not checked",
			set: map[string]any{
				"auth.jwt_signing_key":             strong,
				"mcp.token_secret":                 strong,
				"auth.superuser.create_on_startup": false,
				"auth.superuser.password":          "admin",
				"postgres.password":                "another-long-password",
			},
			want: nil,
		},
		{
			name: "short credentials",
			set: map[string]any{
				"auth.jwt_signing_key":             strong,
				"mcp.token_secret":                 "short",
				"auth.superuser.create_on_startup": true,
				"auth.superuser.password":          "hunter2",
				"postgres.password":                "pg",
			},
			want: []string{"auth.superuser.password", "mcp.token_secret", "postgres.password"},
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
