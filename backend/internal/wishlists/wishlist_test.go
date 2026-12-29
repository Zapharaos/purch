package wishlists

import "testing"

func TestInputValidation(t *testing.T) {
	in := Input{Name: "  Noël ", Visibility: ""}
	in.Normalize()
	if ok, err := in.IsValid(); !ok || in.Visibility != VisibilityPrivate || in.Name != "Noël" {
		t.Fatalf("defaults: %+v %v", in, err)
	}
	bad := Input{Name: "x", Visibility: "friends"}
	if _, err := bad.IsValid(); err != ErrVisibilityInvalid {
		t.Fatalf("got %v", err)
	}
}

func TestItemInputValidation(t *testing.T) {
	cases := map[string]struct {
		in   ItemInput
		want error
	}{
		"ok":             {ItemInput{Label: "Vélo", Link: "https://example.com/velo"}, nil},
		"no label":       {ItemInput{}, ErrLabelRequired},
		"js link":        {ItemInput{Label: "x", Link: "javascript:alert(1)"}, ErrLinkInvalid},
		"relative link":  {ItemInput{Label: "x", Link: "/foo"}, ErrLinkInvalid},
		"negative price": {ItemInput{Label: "x", PriceCents: ptr(int64(-1))}, ErrPriceNegative},
		"bad priority":   {ItemInput{Label: "x", Priority: ptr(3)}, ErrPriorityInvalid},
	}
	for name, c := range cases {
		in := c.in
		in.Normalize()
		if _, err := in.IsValid(); err != c.want {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
}

func TestNewTokenIsUnique(t *testing.T) {
	a, b := NewToken(), NewToken()
	if a == b || len(a) < 40 {
		t.Fatalf("weak tokens: %q %q", a, b)
	}
}

func ptr[T any](v T) *T { return &v }
