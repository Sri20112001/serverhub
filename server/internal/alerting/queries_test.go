package alerting

import (
	"testing"

	"serverhub/internal/testdb"
)

// The number of statements per pass must not depend on how many servers and
// rules there are.
func TestPassQueryCountIsConstant(t *testing.T) {
	db := testdb.Open(t)
	run := func() int {
		t.Helper()
		return testdb.CountQueries(t, db, func() {
			if err := runChecks(db, nil, Thresholds{CPU: 85, RAM: 90, Disk: 80}); err != nil {
				t.Fatal(err)
			}
		})
	}
	add := func(n int) {
		t.Helper()
		for _, q := range []string{
			`INSERT INTO managed_servers (name,status,last_heartbeat) SELECT 's', 'ONLINE', NOW() FROM generate_series(1,?)`,
			`INSERT INTO alert_rules (name,metric,operator,threshold,for_sec) SELECT 'r','cpu','above',90,60 FROM generate_series(1,?)`,
		} {
			if _, err := db.Exec(q, n); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(`INSERT INTO server_metrics (server_id,timestamp,cpu_usage) SELECT id, NOW(), 40 FROM managed_servers`); err != nil {
			t.Fatal(err)
		}
	}
	add(1)
	few := run()
	add(20)
	if many := run(); many != few {
		t.Errorf("1 server and rule: %d queries, 21 of each: %d", few, many)
	}
}
