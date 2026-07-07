package fx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Zapharaos/purch-backend/internal/utils"
)

// FrankfurterProvider fetches ECB reference rates from a Frankfurter API instance
// (https://frankfurter.dev). It is free and needs no API key; the apiKey field is
// only forwarded (as an Authorization header) for future paid providers.
type FrankfurterProvider struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

// NewFrankfurterProvider builds a provider for the given base URL (e.g.
// "https://api.frankfurter.dev/v1"). A zero timeout falls back to 10s.
func NewFrankfurterProvider(baseURL, apiKey string, timeout time.Duration) *FrankfurterProvider {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.frankfurter.dev/v1"
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &FrankfurterProvider{
		baseURL: strings.TrimRight(baseURL, "/"),
		apiKey:  apiKey,
		client:  &http.Client{Timeout: timeout},
	}
}

// frankfurterResponse is the JSON shape returned by the historical endpoint.
// `date` reflects the actual working day used (may precede the requested date).
type frankfurterResponse struct {
	Amount float64            `json:"amount"`
	Base   string             `json:"base"`
	Date   string             `json:"date"`
	Rates  map[string]float64 `json:"rates"`
}

// RateOn returns the rate (units of `to` per 1 unit of `from`) on the given date.
// Endpoint: GET {baseURL}/{YYYY-MM-DD}?base={from}&symbols={to}.
func (p *FrankfurterProvider) RateOn(date utils.Date, from, to string) (float64, error) {
	day := date.Time.Format(utils.DateLayout)
	endpoint := fmt.Sprintf("%s/%s?base=%s&symbols=%s",
		p.baseURL, day, url.QueryEscape(from), url.QueryEscape(to))

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("fx provider returned status %d for %s->%s on %s", resp.StatusCode, from, to, day)
	}

	var body frankfurterResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, err
	}

	rate, ok := body.Rates[to]
	if !ok || rate <= 0 {
		return 0, fmt.Errorf("fx provider did not return a rate for %s->%s on %s", from, to, day)
	}
	return rate, nil
}
