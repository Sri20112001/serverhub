package database_test

import (
	"testing"

	"serverhub/internal/testdb"
)

// Installs created before an index was added must gain it on the next start.
func TestIndexesAddedToExistingInstall(t *testing.T) {
	db := testdb.Open(t)
	exists := func(name string) (ok bool) {
		t.Helper()
		if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE indexname=?)`, name).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	// Put the database back into the old layout.
	for _, q := range []string{
		`DROP INDEX idx_alerts_open, idx_app_logs_level_recent, idx_app_logs_message_trgm`,
		`CREATE INDEX idx_app_logs_level ON app_logs (level)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	testdb.Reopen(t, db)
	for _, name := range []string{"idx_alerts_open", "idx_app_logs_level_recent", "idx_app_logs_message_trgm"} {
		if !exists(name) {
			t.Errorf("index %s was not created", name)
		}
	}
	if exists("idx_app_logs_level") {
		t.Error("idx_app_logs_level is covered by idx_app_logs_level_recent and should be gone")
	}
}

func TestSettingsCache(t *testing.T) {
	db := testdb.Open(t)
	read := func() string {
		t.Helper()
		m, err := db.Settings()
		if err != nil {
			t.Fatal(err)
		}
		return m["k"]
	}
	if read() != "" {
		t.Fatal("want no settings on a fresh install")
	}
	if err := db.SaveSettings(map[string]string{"k": "1", "other": "x"}); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "1" {
		t.Fatalf("a save must be visible at once, got %q", got)
	}
	if err := db.SaveSettings(map[string]string{"k": "2"}); err != nil {
		t.Fatal(err)
	}
	if n := testdb.CountQueries(t, db, func() {
		if got := read(); got != "2" {
			t.Errorf("want 2, got %q", got)
		}
		read()
	}); n != 1 {
		t.Errorf("two reads after a save: want 1 query, got %d", n)
	}
	if m, _ := db.Settings(); m["other"] != "x" {
		t.Error("saving one key must keep the others")
	}
}
