package httputils

import (
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	cases := []struct {
		name    string
		remote  string
		headers map[string]string
		want    string
	}{
		{name: "proxy-set X-Real-IP", remote: "172.18.0.5:41000", headers: map[string]string{"X-Real-IP": "203.0.113.7"}, want: "203.0.113.7"},
		{
			name:    "forged X-Forwarded-For is ignored",
			remote:  "172.18.0.5:41000",
			headers: map[string]string{"X-Forwarded-For": "1.2.3.4, 203.0.113.7", "X-Real-IP": "203.0.113.7"},
			want:    "203.0.113.7",
		},
		{name: "no proxy header: connection address", remote: "198.51.100.9:5555", headers: map[string]string{"X-Forwarded-For": "1.2.3.4"}, want: "198.51.100.9"},
		{name: "address without port", remote: "198.51.100.9", want: "198.51.100.9"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tc.remote
			for k, v := range tc.headers {
				r.Header.Set(k, v)
			}
			if got := ClientIP(r); got != tc.want {
				t.Fatalf("ClientIP = %q, want %q", got, tc.want)
			}
		})
	}
}
