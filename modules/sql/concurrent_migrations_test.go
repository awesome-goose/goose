package sql

import (
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"gorm.io/gorm"
)

type createConcurrent struct{ BaseMigration }

func (createConcurrent) MigrationName() string { return "test/create-concurrent" }
func (createConcurrent) Run(q *Query) error {
	_, err := q.Exec(`CREATE TABLE "GooseConcurrent" (id int PRIMARY KEY)`) // no IF NOT EXISTS: a second run fails
	return err
}

// TestMigrationsFromNodesThatBootTogether: six nodes migrating one empty database at once all
// succeed, and the migration runs once (they used to race on CREATE TABLE).
func TestMigrationsFromNodesThatBootTogether(t *testing.T) {
	host := os.Getenv("GOOSE_TEST_DB_HOST")
	if host == "" {
		t.Skip("GOOSE_TEST_DB_HOST not set — skipping (needs a real Postgres)")
	}
	port, _ := strconv.Atoi(os.Getenv("GOOSE_TEST_DB_PORT"))
	if port == 0 {
		port = 5432
	}
	user := os.Getenv("GOOSE_TEST_DB_USER")
	if user == "" {
		user = "postgres"
	}
	cfg := func(name string) *Config {
		return &Config{Dialect: "postgres", Host: host, Port: port, User: user, Pass: os.Getenv("GOOSE_TEST_DB_PASS"), Name: name, SSLMode: "disable"}
	}
	open := func(name string) *gorm.DB {
		c := cfg(name)
		db, err := gorm.Open(postgresDialector(PostgresDSN(c), c.TimeZone), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	admin := open("postgres")
	name := fmt.Sprintf("goose_concurrent_%d", time.Now().UnixNano()%1e9)
	if err := admin.Exec(`CREATE DATABASE ` + name).Error; err != nil {
		t.Skipf("cannot create a database: %v", err)
	}
	t.Cleanup(func() { admin.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`) })

	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		db := open(name) // each node has its own pool
		go func() { errs <- Migrate(db, []Migration{createConcurrent{}}) }()
	}
	for i := 0; i < 6; i++ {
		if err := <-errs; err != nil {
			t.Errorf("node %d: %v", i, err)
		}
	}
	var n int64
	open(name).Model(&MigrationRecord{}).Where("name = ?", "test/create-concurrent").Count(&n)
	if n != 1 {
		t.Fatalf("recorded %d times, want once", n)
	}
}
