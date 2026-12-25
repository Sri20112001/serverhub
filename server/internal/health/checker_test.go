package health

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"serverhub/internal/testdb"
)

func TestCheckStoresEveryResultInOneUpdate(t *testing.T) {
	db := testdb.Open(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	pid, err := db.InsertID(`INSERT INTO projects (name, health_url) VALUES ('p', ?)`, srv.URL+"/bad")
	if err != nil {
		t.Fatal(err)
	}
	add := func(from, to int) {
		t.Helper()
		for i := from; i < to; i++ {
			path := "/ok"
			if i%2 == 1 {
				path = "/bad"
			}
			if _, err := db.Exec(`INSERT INTO services (project_id, name, health_url) VALUES (?,?,?)`,
				pid, fmt.Sprintf("s%02d", i), srv.URL+path); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(0, 2)
	check(db, nil) // first pass moves everything out of "unknown"
	few := testdb.CountQueries(t, db, func() { check(db, nil) })
	add(2, 20)
	if many := testdb.CountQueries(t, db, func() { check(db, nil) }); many != few {
		t.Errorf("2 services: %d queries, 20 services: %d", few, many)
	}

	var healthy, down, timed int
	if err := db.QueryRow(`SELECT COUNT(*) FILTER (WHERE status='HEALTHY' AND health_url LIKE '%/ok'),
		COUNT(*) FILTER (WHERE status='DOWN' AND health_url LIKE '%/bad'),
		COUNT(*) FILTER (WHERE response_time_ms IS NOT NULL AND last_health=status AND last_health_at<>'')
		FROM services`).Scan(&healthy, &down, &timed); err != nil {
		t.Fatal(err)
	}
	if healthy != 10 || down != 10 || timed != 20 {
		t.Errorf("want 10 healthy, 10 down, 20 timed; got %d, %d, %d", healthy, down, timed)
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM projects WHERE id=?`, pid).Scan(&status); err != nil || status != "DOWN" {
		t.Errorf("project status %q, err %v", status, err)
	}
}
