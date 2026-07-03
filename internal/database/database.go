package database

// Databases holds all the database connections
type Databases struct {
	postgres PostgresDB
	redis    RedisDB
	geoip    GeoIPDB
}

// Postgres returns the postgres database connection
func (db *Databases) Postgres() PostgresDB {
	return db.postgres
}

// Redis returns the redis database connection
func (db *Databases) Redis() RedisDB {
	return db.redis
}

// GeoIP returns a pointer to the GeoIP database. The pointer is stable for the
// lifetime of the Databases value; callers must not store the result beyond the
// scope of a single call site.
func (db *Databases) GeoIP() *GeoIPDB {
	return &db.geoip
}

// SetPostgres sets the postgres database connection while preserving other connections
func (db *Databases) SetPostgres(postgres PostgresDB) {
	db.postgres.Close()
	db.postgres = postgres
}

// SetRedis sets the redis database connection while preserving other connections
func (db *Databases) SetRedis(redis RedisDB) {
	db.redis.Close()
	db.redis = redis
}

// CloseAll closes all database connections including GeoIP.
func (db *Databases) CloseAll() {
	db.postgres.Close()
	db.redis.Close()
	db.geoip.Close()
}

var _databases Databases

// DB returns the global Databases struct
func DB() *Databases {
	return &_databases
}

// ReplaceGlobals replaces the global Databases struct with the provided one
func ReplaceGlobals(databases Databases) func() {
	prev := _databases
	_databases = databases
	return func() { _databases = prev }
}
