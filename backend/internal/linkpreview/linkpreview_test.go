package linkpreview

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestIsPublic(t *testing.T) {
	blocked := []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254",
		"0.0.0.0", "100.64.0.1", "::1", "fe80::1", "fc00::1", "::ffff:127.0.0.1", "224.0.0.1"}
	for _, s := range blocked {
		if IsPublic(netip.MustParseAddr(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	for _, s := range []string{"93.184.216.34", "2606:4700::6810:85e5"} {
		if !IsPublic(netip.MustParseAddr(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
}

func TestFetchBlocksPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<title>secret</title>"))
	}))
	defer srv.Close()

	f := New(Options{})
	if _, err := f.Fetch(context.Background(), srv.URL); !errors.Is(err, ErrBlocked) {
		t.Fatalf("loopback fetch: got %v, want ErrBlocked", err)
	}
	if _, err := f.Fetch(context.Background(), "http://localhost:1/"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("localhost fetch: got %v, want ErrBlocked", err)
	}
}

func TestValidateURL(t *testing.T) {
	for _, s := range []string{"file:///etc/passwd", "gopher://x", "javascript:alert(1)", "/relative", "http://user:pw@example.com/"} {
		if _, err := ValidateURL(s); !errors.Is(err, ErrInvalidURL) {
			t.Errorf("%q: got %v", s, err)
		}
	}
}

func TestRedirectLimitAndBodyCap(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/loop":
			http.Redirect(w, r, srv.URL+"/loop", http.StatusFound)
		case "/big":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<title>Big</title>" + strings.Repeat("x", 4096) + `<meta property="og:site_name" content="late">`))
		case "/pdf":
			w.Header().Set("Content-Type", "application/pdf")
		}
	}))
	defer srv.Close()

	f := New(Options{AllowPrivate: true, MaxBody: 1024})
	if _, err := f.Fetch(context.Background(), srv.URL+"/loop"); !errors.Is(err, ErrFetch) {
		t.Fatalf("redirect loop: got %v", err)
	}
	res, err := f.Fetch(context.Background(), srv.URL+"/big")
	if err != nil || res.Title != "Big" || res.SiteName == "late" {
		t.Fatalf("body cap: %+v %v", res, err)
	}
	if _, err := f.Fetch(context.Background(), srv.URL+"/pdf"); !errors.Is(err, ErrNotHTML) {
		t.Fatalf("pdf: got %v", err)
	}
}

func TestParseOpenGraph(t *testing.T) {
	doc := `<html><head><title>Fallback</title>
		<meta property="og:title" content="Vélo gravel 2027">
		<meta property="og:site_name" content="Décathlon">
		<meta property="og:image" content="/img/velo.jpg">
		<meta property="product:price:amount" content="1 299,99">
		<meta property="product:price:currency" content="eur">
		</head></html>`
	base, _ := url.Parse("https://shop.example.com/p/velo")
	r := Parse(strings.NewReader(doc), base)
	if r.Title != "Vélo gravel 2027" || r.SiteName != "Décathlon" || r.Currency != "EUR" {
		t.Fatalf("meta: %+v", r)
	}
	if r.PriceCents == nil || *r.PriceCents != 129999 {
		t.Fatalf("price: %v", r.PriceCents)
	}
	if r.ImageURL != "https://shop.example.com/img/velo.jpg" {
		t.Fatalf("image: %q", r.ImageURL)
	}
}

func TestParseJSONLD(t *testing.T) {
	doc := `<html><head><title>Store</title><script type="application/ld+json">
		{"@context":"https://schema.org","@graph":[{"@type":"Product","name":"Livre de cuisine",
		"image":["https://cdn.example.com/a.png"],"offers":{"@type":"Offer","price":24.9,"priceCurrency":"EUR"}}]}
		</script></head></html>`
	r := Parse(strings.NewReader(doc), nil)
	if r.Title != "Livre de cuisine" || r.PriceCents == nil || *r.PriceCents != 2490 || r.Currency != "EUR" {
		t.Fatalf("json-ld: %+v", r)
	}
}

func TestParsePriceCents(t *testing.T) {
	cases := map[string]int64{"12": 1200, "12,99": 1299, "1,299.50": 129950, "1.299,50": 129950,
		"1 299,99 €": 129999, "$1,299": 129900, "0.5": 50}
	for in, want := range cases {
		if got, ok := ParsePriceCents(in); !ok || got != want {
			t.Errorf("%q: got %d (%v), want %d", in, got, ok, want)
		}
	}
	if _, ok := ParsePriceCents("gratuit"); ok {
		t.Error("non-numeric price parsed")
	}
}

func TestTrimSiteSuffix(t *testing.T) {
	cases := map[string]string{
		"Vivo Support - Noir : Amazon.fr: Informatique": "Vivo Support - Noir",
		"Casque Sony | Fnac":                            "Casque Sony | Fnac",
		"Casque Sony | Fnac.com":                        "Casque Sony | Fnac.com",
		"Amazon Echo":                                   "Amazon Echo",
	}
	for in, want := range cases {
		if got := TrimSiteSuffix(in, "amazon.fr"); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if got := TrimSiteSuffix("Casque Sony | Fnac", "fnac.com"); got != "Casque Sony" {
		t.Errorf("fnac: got %q", got)
	}
}

func TestParseShopFallbacks(t *testing.T) {
	page := `<html><head><title>x</title><meta name="title" content="Support écran : Amazon.fr"/>
<link rel="shortcut icon" href="/favicon.png"><link rel="apple-touch-icon" href="/touch.png"></head><body>
<span class="a-price"><span class="a-offscreen">69,99 €</span></span>
<img id="landingImage" src="data:image/gif;base64,xx" data-old-hires="https://img.example/big.jpg"></body></html>`
	base, _ := url.Parse("https://www.amazon.fr/dp/X")
	r := Parse(strings.NewReader(page), base)
	if r.Title != "Support écran : Amazon.fr" || r.PriceCents == nil || *r.PriceCents != 6999 || r.Currency != "EUR" {
		t.Fatalf("got %+v", r)
	}
	if r.ImageURL != "https://img.example/big.jpg" || r.IconURL != "https://www.amazon.fr/touch.png" {
		t.Fatalf("images: %q %q", r.ImageURL, r.IconURL)
	}
}
