package alerting

import (
	"testing"

	"serverhub/internal/testdb"
)

func TestDeletedServersDoNotAlert(t *testing.T) {
	db := testdb.Open(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	live, err := db.InsertID(`INSERT INTO managed_servers (name) VALUES ('live')`)
	if err != nil {
		t.Fatal(err)
	}
	gone := live + 1
	for _, id := range []int64{live, gone} {
		exec(`INSERT INTO server_metrics (server_id,timestamp,cpu_usage) VALUES (?,NOW(),99)`, id)
		exec(`INSERT INTO alert_rules (server_id,name,metric,operator,threshold,severity,enabled) VALUES (?,'r','cpu','above',50,'WARNING',true)`, id)
	}
	exec(`INSERT INTO alerts (server_id,condition,status) VALUES (?,'ram_high','TRIGGERED')`, gone)

	if err := runChecks(db, nil, Thresholds{CPU: 85, RAM: 90, Disk: 80}); err != nil {
		t.Fatal(err)
	}
	open := func(id int64) (n int) {
		if err := db.QueryRow(`SELECT COUNT(*) FROM alerts WHERE server_id=? AND status='TRIGGERED'`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := open(gone); n != 0 {
		t.Errorf("deleted server has %d open alerts", n)
	}
	if n := open(live); n != 2 {
		t.Errorf("live server: want 2 open alerts, got %d", n)
	}
}
