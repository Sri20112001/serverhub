package database

// Settings returns every app_settings row by key. The map is cached and
// shared, so callers must not modify it; write through SaveSettings.
func (d *DB) Settings() (map[string]string, error) {
	return d.settings.Get(func() (map[string]string, error) {
		rows, err := d.Query(`SELECT key, value FROM app_settings`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		m := map[string]string{}
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				return nil, err
			}
			m[k] = v
		}
		return m, rows.Err()
	})
}

// SaveSettings upserts the given keys in one statement; other keys keep
// their value.
func (d *DB) SaveSettings(values map[string]string) error {
	keys := make([]string, 0, len(values))
	vals := make([]string, 0, len(values))
	for k, v := range values {
		keys = append(keys, k)
		vals = append(vals, v)
	}
	_, err := d.Exec(`INSERT INTO app_settings (key, value)
		SELECT * FROM unnest(?::text[], ?::text[])
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, keys, vals)
	d.settings.Invalidate()
	return err
}
