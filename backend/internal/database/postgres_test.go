package database

import (
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/spf13/viper"
)

// unconnected opens the pool without reaching a server.
type unconnected struct{}

func (unconnected) Connect() (*sqlx.DB, error) { return sqlx.Open("postgres", "") }

// Reads the real configuration: the limits were ignored when its keys and the code disagreed.
func TestPoolLimitsComeFromTheConfiguration(t *testing.T) {
	t.Cleanup(viper.Reset)
	viper.SetConfigFile("../../config/config.yaml")
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	db := NewPostgresDB(unconnected{})
	defer db.Close()
	if got := db.DB.Stats().MaxOpenConnections; got != 10 {
		t.Errorf("at most %d open connections, want 10", got)
	}
}
