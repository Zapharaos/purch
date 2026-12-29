package database

import (
	"net"
	"sync"

	"github.com/oschwald/maxminddb-golang"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

type iplocateRecord struct {
	CountryCode string `maxminddb:"country_code"`
}

// GeoIPDB holds the MaxMind GeoLite2-Country database reader.
type GeoIPDB struct {
	mu     sync.RWMutex
	reader *maxminddb.Reader
}

// Init loads the MaxMind GeoLite2-Country database from the path configured at
// geoip.db_path. If the path is empty or the file cannot be opened, geo-IP
// lookups are silently disabled — no other functionality is affected.
func (g *GeoIPDB) Init() {
	path := viper.GetString("geoip.db_path")
	if path == "" {
		zap.L().Info("geoip: db_path not configured — geo-IP lookups disabled")
		return
	}
	r, err := maxminddb.Open(path)
	if err != nil {
		zap.L().Warn("geoip: failed to open database — geo-IP lookups disabled",
			zap.String("path", path), zap.Error(err))
		return
	}
	g.mu.Lock()
	g.reader = r
	g.mu.Unlock()
	zap.L().Info("geoip: database loaded", zap.String("path", path))
}

// CountryForIP returns the ISO 3166-1 alpha-2 country code (e.g. "FR", "US")
// for the given IP address string. Returns "" when the geo-IP database is not
// loaded, the IP cannot be parsed, or no country record is found.
// Loopback addresses (::1, 127.0.0.1) are substituted with geoip.dev_country
// when set, to allow geo-blocking to be tested locally.
// The IP is used only for the in-memory lookup and is never stored.
func (g *GeoIPDB) CountryForIP(ip string) string {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return ""
	}
	if parsed.IsLoopback() {
		return viper.GetString("geoip.dev_country")
	}
	g.mu.RLock()
	r := g.reader
	g.mu.RUnlock()
	if r == nil {
		return ""
	}
	var record iplocateRecord
	if err := r.Lookup(parsed, &record); err != nil || record.CountryCode == "" {
		return ""
	}
	return record.CountryCode
}

// IsHealthy reports whether the database is loaded and ready for lookups.
func (g *GeoIPDB) IsHealthy() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.reader != nil
}

// Close releases the database file handle. Call on application shutdown.
func (g *GeoIPDB) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.reader != nil {
		_ = g.reader.Close()
		g.reader = nil
	}
}
