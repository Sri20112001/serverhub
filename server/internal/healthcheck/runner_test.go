package healthcheck

import (
	"testing"
	"time"

	"serverhub/internal/testdb"
)

func TestIntervalAndNotifications(t *testing.T) {
	db := testdb.Open(t)
	if _, err := db.Exec(`INSERT INTO users (username,password_hash,role) VALUES ('a','x','admin')`); err != nil {
		t.Fatal(err)
	}
	id, err := db.InsertID(`INSERT INTO health_checks (name,type,target,interval,timeout) VALUES ('web','tcp','127.0.0.1:1',600,1)`)
	if err != nil {
		t.Fatal(err)
	}
	count := func(q string) (n int) {
		if err := db.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	run := func() {
		runAll(db, nil)
		for i := 0; i < 100; i++ {
			busy := false
			running.Range(func(_, _ any) bool { busy = true; return false })
			if !busy {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("probe did not finish")
	}
	const results = `SELECT COUNT(*) FROM health_check_results`
	const notes = `SELECT COUNT(*) FROM in_app_notifications`

	run()
	run() // not due again for 10 minutes
	if n := count(results); n != 1 {
		t.Fatalf("results: want 1, got %d", n)
	}
	if n := count(notes); n != 1 {
		t.Fatalf("notifications: want 1, got %d", n)
	}
	if _, err := db.Exec(`UPDATE health_checks SET last_checked_at=NOW() - INTERVAL '601 seconds' WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	run() // due, still down: recorded but not announced again
	if r, n := count(results), count(notes); r != 2 || n != 1 {
		t.Fatalf("still down: results=%d notifications=%d", r, n)
	}
}

func TestTransition(t *testing.T) {
	for _, c := range []struct{ prev, now, want string }{
		{"UNKNOWN", "DOWN", "Health check failed: x"},
		{"UP", "DOWN", "Health check failed: x"},
		{"DOWN", "UP", "Health check recovered: x"},
		{"DOWN", "DOWN", ""}, {"UNKNOWN", "UP", ""}, {"UP", "UP", ""},
	} {
		if got := transition("x", c.prev, c.now); got != c.want {
			t.Errorf("%s->%s: got %q, want %q", c.prev, c.now, got, c.want)
		}
	}
}
