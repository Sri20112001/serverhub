package alerting

import (
	"testing"

	"serverhub/internal/database"
	"serverhub/internal/testdb"
)

func TestBreached(t *testing.T) {
	cases := []struct {
		name      string
		low, high float64
		operator  string
		threshold float64
		want      bool
	}{
		{"above fires", 91, 91, "above", 90, true},
		{"above quiet", 89, 89, "above", 90, false},
		{"above equal is not breach", 90, 90, "above", 90, false},
		{"above needs the whole window", 89, 95, "above", 90, false},
		{"below fires", 9, 9, "below", 10, true},
		{"below quiet", 11, 11, "below", 10, false},
		{"below equal is not breach", 10, 10, "below", 10, false},
		{"below needs the whole window", 4, 11, "below", 10, false},
	}
	for _, tc := range cases {
		if got := breached(tc.low, tc.high, tc.operator, tc.threshold); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRuleCondition(t *testing.T) {
	if ruleCondition(7) != "rule:7" {
		t.Errorf("condition key wrong: %q", ruleCondition(7))
	}
}

// evalRules runs one custom-rule pass.
func evalRules(t *testing.T, db *database.DB) {
	t.Helper()
	open, err := loadOpenAlerts(db)
	if err != nil {
		t.Fatal(err)
	}
	(&pass{db: db, open: open}).checkCustomRules()
}

func TestEvalCustomRuleFiresAndResolves(t *testing.T) {
	db := testdb.Open(t)
	sid, err := db.InsertID(`INSERT INTO managed_servers (name) VALUES ('ruleship')`)
	if err != nil {
		t.Fatal(err)
	}
	rid, err := db.InsertID(`
		INSERT INTO alert_rules (server_id,name,metric,operator,threshold,severity,for_sec,enabled,created_by,created_at,updated_at)
		VALUES ($1,'hot cpu','cpu','above',90,'WARNING',0,true,'test',NOW(),NOW())`, sid)
	if err != nil {
		t.Fatal(err)
	}

	insertMetric := func(cpu float64) {
		t.Helper()
		if _, err := db.Exec(`
			INSERT INTO server_metrics (server_id,timestamp,cpu_usage,memory_usage,memory_used_mb,disk_usage,disk_used_gb,net_rx,net_tx,load_avg1,uptime_sec)
			VALUES ($1,NOW(),$2,0,0,0,0,0,0,0,0)`, sid, cpu); err != nil {
			t.Fatal(err)
		}
	}

	insertMetric(95)
	evalRules(t, db)
	if got := alertStatus(t, db, ruleCondition(uint(rid))); got != "TRIGGERED" {
		t.Fatalf("want TRIGGERED, got %q", got)
	}

	// Second pass must not duplicate the open alert.
	evalRules(t, db)
	if got := alertCount(t, db, ruleCondition(uint(rid))); got != 1 {
		t.Fatalf("want 1 alert row, got %d", got)
	}

	// Fresh cool sample resolves it (ForSec=0 evaluates latest only).
	insertMetric(10)
	evalRules(t, db)
	if got := alertStatus(t, db, ruleCondition(uint(rid))); got != "RESOLVED" {
		t.Fatalf("want RESOLVED, got %q", got)
	}
}

func TestEvalCustomRuleSustained(t *testing.T) {
	db := testdb.Open(t)
	sid, err := db.InsertID(`INSERT INTO managed_servers (name) VALUES ('steadyship')`)
	if err != nil {
		t.Fatal(err)
	}
	rid, err := db.InsertID(`
		INSERT INTO alert_rules (server_id,name,metric,operator,threshold,severity,for_sec,enabled,created_by,created_at,updated_at)
		VALUES ($1,'hot cpu 5m','cpu','above',90,'WARNING',300,true,'test',NOW(),NOW())`, sid)
	if err != nil {
		t.Fatal(err)
	}

	// One hot, one cool sample inside the window: no fire.
	if _, err := db.Exec(`
		INSERT INTO server_metrics (server_id,timestamp,cpu_usage,memory_usage,memory_used_mb,disk_usage,disk_used_gb,net_rx,net_tx,load_avg1,uptime_sec)
		VALUES ($1,NOW()-INTERVAL '200 seconds',95,0,0,0,0,0,0,0,0),
		       ($1,NOW()-INTERVAL '100 seconds',10,0,0,0,0,0,0,0,0)`, sid); err != nil {
		t.Fatal(err)
	}
	evalRules(t, db)
	if got := alertCount(t, db, ruleCondition(uint(rid))); got != 0 {
		t.Fatalf("mixed window should not fire, got %d rows", got)
	}

	// Cool sample ages out of the window: fires.
	if _, err := db.Exec(`DELETE FROM server_metrics WHERE server_id=$1 AND cpu_usage < 50`, sid); err != nil {
		t.Fatal(err)
	}
	evalRules(t, db)
	if got := alertStatus(t, db, ruleCondition(uint(rid))); got != "TRIGGERED" {
		t.Fatalf("sustained breach should fire, got %q", got)
	}
}

func alertStatus(t *testing.T, db *database.DB, cond string) string {
	t.Helper()
	var status string
	if err := db.QueryRow(`SELECT status FROM alerts WHERE condition=$1 ORDER BY triggered_at DESC LIMIT 1`, cond).Scan(&status); err != nil {
		t.Fatalf("alert row missing for %s: %v", cond, err)
	}
	return status
}

func alertCount(t *testing.T, db *database.DB, cond string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM alerts WHERE condition=$1`, cond).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
