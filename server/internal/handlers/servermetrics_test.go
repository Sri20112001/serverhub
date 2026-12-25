package handlers

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"serverhub/internal/testdb"
)

func TestMetricsCoverWholeRange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testdb.Open(t)
	if _, err := db.Exec(`INSERT INTO server_metrics (server_id,timestamp,cpu_usage)
		SELECT 1, NOW() - i * INTERVAL '1 minute', 40 FROM generate_series(0, 43199) i`); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.GET("/servers/:id/metrics", (&ServersHandler{DB: db}).Metrics)
	for rng, span := range map[string]time.Duration{
		"1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour,
	} {
		w := doReq(t, r, "GET", "/servers/1/metrics?range="+rng, nil, nil)
		var body struct {
			Points []struct {
				Timestamp time.Time `json:"timestamp"`
				CPUUsage  float64   `json:"cpuUsage"`
			} `json:"points"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d %v", rng, w.Code, err)
		}
		p := body.Points
		if len(p) < 50 || len(p) > 1500 {
			t.Fatalf("%s: %d points", rng, len(p))
		}
		if got := p[len(p)-1].Timestamp.Sub(p[0].Timestamp); got < span*95/100 {
			t.Errorf("%s: covers only %s", rng, got)
		}
		if time.Since(p[len(p)-1].Timestamp) > time.Minute {
			t.Errorf("%s: newest sample missing", rng)
		}
		if p[0].CPUUsage != 40 {
			t.Errorf("%s: cpu %v", rng, p[0].CPUUsage)
		}
	}
}
