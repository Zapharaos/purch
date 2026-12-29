package secrets

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func setKey(t *testing.T, env, key string) {
	t.Helper()
	viper.Set("app.env", env)
	viper.Set("auth.encryption_key", key)
	t.Cleanup(viper.Reset)
}

var strongKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, keySize))

func TestEncryptIsBoundToItsOwner(t *testing.T) {
	setKey(t, "production", strongKey)
	data, err := Encrypt("s3cret", "totp:alice")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("s3cret")) {
		t.Fatal("plaintext visible in the stored value")
	}
	if got, err := Decrypt(data, "totp:alice"); err != nil || got != "s3cret" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := Decrypt(data, "totp:bob"); err == nil {
		t.Error("value of another owner decrypted")
	}
	data[len(data)-1] ^= 1
	if _, err := Decrypt(data, "totp:alice"); err == nil {
		t.Error("tampered value decrypted")
	}
	if _, err := Decrypt([]byte("short"), "totp:alice"); err == nil {
		t.Error("truncated value decrypted")
	}
}

func TestKeyRequirements(t *testing.T) {
	for name, tc := range map[string]struct {
		env, key string
		ok       bool
	}{
		"dev default in development": {"development", DevKey, true},
		"dev default in production":  {"production", DevKey, false},
		"strong key in production":   {"production", strongKey, true},
		"missing":                    {"production", "", false},
		"not base64":                 {"production", "not base64!", false},
		"too short":                  {"production", base64.StdEncoding.EncodeToString([]byte("short")), false},
	} {
		t.Run(name, func(t *testing.T) {
			setKey(t, tc.env, tc.key)
			_, err := Encrypt("x", "y")
			if Available() != tc.ok || (err == nil) != tc.ok {
				t.Fatalf("available=%v err=%v, want ok=%v", Available(), err, tc.ok)
			}
			if !tc.ok && !errors.Is(err, ErrUnavailable) {
				t.Errorf("got %v, want ErrUnavailable", err)
			}
		})
	}
}

// The value refused in production must be the one shipped in config.yaml.
func TestDevKeyMatchesConfig(t *testing.T) {
	config, err := os.ReadFile("../../config/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), `encryption_key: "`+DevKey+`"`) {
		t.Error("config.yaml does not ship DevKey: the insecure default would be accepted in production")
	}
}
