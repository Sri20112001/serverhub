package database

import (
	"fmt"
	"log"

	"gorm.io/gorm"
)

// searchIndexes back the substring search over app_logs (LIKE '%term%'),
// which a B-tree index cannot serve. They need the pg_trgm extension.
var searchIndexes = map[string]string{
	"idx_app_logs_message_trgm":  `app_logs USING gin (message gin_trgm_ops)`,
	"idx_app_logs_action_trgm":   `app_logs USING gin (action gin_trgm_ops)`,
	"idx_app_logs_resource_trgm": `app_logs USING gin (resource gin_trgm_ops)`,
}

// supersededIndexes are single-column indexes from older installs that are
// now the leading column of a composite index. Keeping both would only slow
// down inserts.
var supersededIndexes = map[string]string{
	"idx_deployments_project_id":        "idx_deployments_project_recent",
	"idx_backups_project_id":            "idx_backups_project_recent",
	"idx_alerts_status":                 "idx_alerts_status_recent",
	"idx_in_app_notifications_username": "idx_notifications_user_recent",
	"idx_app_logs_level":                "idx_app_logs_level_recent",
	"idx_app_logs_source":               "idx_app_logs_source_recent",
	"idx_app_logs_project_id":           "idx_app_logs_project_recent",
}

// ensureIndexes brings the indexes of existing tables in line with the model
// tags, since CreateTable only runs for new tables. Indexes affect speed, not
// correctness, so one that cannot be built is logged and startup continues.
func (d *DB) ensureIndexes() error {
	existing, err := d.indexNames()
	if err != nil {
		return fmt.Errorf("list indexes: %w", err)
	}
	for _, m := range entities {
		stmt := &gorm.Statement{DB: d.GDB}
		if err := stmt.Parse(m); err != nil {
			return fmt.Errorf("parse model: %w", err)
		}
		for _, idx := range stmt.Schema.ParseIndexes() {
			if existing[idx.Name] {
				continue
			}
			log.Printf("database: building index %s", idx.Name)
			if err := d.GDB.Migrator().CreateIndex(m, idx.Name); err != nil {
				log.Printf("WARNING: index %s not created: %v", idx.Name, err)
				continue
			}
			existing[idx.Name] = true
		}
	}
	for old, replacement := range supersededIndexes {
		if !existing[old] || !existing[replacement] {
			continue
		}
		if _, err := d.SQL.Exec(`DROP INDEX IF EXISTS ` + old); err != nil {
			log.Printf("WARNING: index %s not dropped: %v", old, err)
		}
	}
	if _, err := d.SQL.Exec(`CREATE EXTENSION IF NOT EXISTS pg_trgm`); err != nil {
		log.Printf("WARNING: pg_trgm unavailable, log search stays unindexed: %v", err)
		return nil
	}
	for name, def := range searchIndexes {
		if existing[name] {
			continue
		}
		log.Printf("database: building index %s", name)
		if _, err := d.SQL.Exec(`CREATE INDEX IF NOT EXISTS ` + name + ` ON ` + def); err != nil {
			log.Printf("WARNING: index %s not created: %v", name, err)
		}
	}
	return nil
}

func (d *DB) indexNames() (map[string]bool, error) {
	rows, err := d.SQL.Query(`SELECT indexname FROM pg_indexes WHERE schemaname=CURRENT_SCHEMA()`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names[n] = true
	}
	return names, rows.Err()
}
