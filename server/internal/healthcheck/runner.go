// Package healthcheck runs periodic HTTP, TCP, and Ping probes.
package healthcheck

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"serverhub/internal/alerting"
	"serverhub/internal/database"
	"serverhub/internal/events"
	"serverhub/internal/notify"
)

// tick is how often due checks are looked for; each check has its own interval.
const tick = 5 * time.Second

// running holds the ids of probes in flight, so a probe slower than the tick
// is not started twice.
var running sync.Map

func StartLoop(db *database.DB, broker *events.Broker) {
	go func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		runAll(db, broker)
		for range t.C {
			runAll(db, broker)
		}
	}()
}

func runAll(db *database.DB, broker *events.Broker) {
	rows, err := db.Query(`
		SELECT id, name, type, target, timeout, expected_status, status, server_id
		FROM health_checks
		WHERE enabled=true AND (last_checked_at IS NULL
		   OR last_checked_at <= NOW() - (interval * INTERVAL '1 second'))`)
	if err != nil {
		log.Printf("healthcheck: query: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var ck check
		if err := rows.Scan(&ck.id, &ck.name, &ck.typ, &ck.target, &ck.timeout,
			&ck.expectedStatus, &ck.prevStatus, &ck.serverID); err != nil {
			log.Printf("healthcheck: scan: %v", err)
			continue
		}
		if _, busy := running.LoadOrStore(ck.id, true); busy {
			continue
		}
		go func() {
			defer running.Delete(ck.id)
			probe(db, broker, ck)
		}()
	}
}

type check struct {
	id                      uint
	name, typ, target       string
	timeout, expectedStatus int
	prevStatus              string
	serverID                *uint
}

func probe(db *database.DB, broker *events.Broker, ck check) {
	start := time.Now()
	status, errMsg := runProbe(ck.typ, ck.target, ck.timeout, ck.expectedStatus)
	ms := time.Since(start).Milliseconds()
	now := time.Now().UTC()

	_, _ = db.Exec(`
		INSERT INTO health_check_results (health_check_id, timestamp, status, response_time_ms, error)
		VALUES ($1,$2,$3,$4,$5)`, ck.id, now, status, ms, errMsg)

	_, _ = db.Exec(`
		UPDATE health_checks SET status=$1, response_time_ms=$2, last_checked_at=$3, updated_at=$3
		WHERE id=$4`, status, ms, now, ck.id)

	if title := transition(ck.name, ck.prevStatus, status); title != "" {
		body := ck.target
		if errMsg != "" {
			body += ": " + errMsg
		}
		alerting.NotifyAllUsers(db, ck.serverID, title, body, "alert")
		notify.Send(db, notify.EventThreshold, title, body)
	}

	if broker != nil {
		broker.Publish("healthcheck.result", map[string]interface{}{
			"id": ck.id, "status": status, "responseTimeMs": ms,
		})
	}
}

// transition returns the notification title for a status change, or "" when
// there is nothing to report.
func transition(name, prev, status string) string {
	switch {
	case status == "DOWN" && prev != "DOWN":
		return "Health check failed: " + name
	case status == "UP" && prev == "DOWN":
		return "Health check recovered: " + name
	}
	return ""
}

func runProbe(typ, target string, timeout, expectedStatus int) (status, errMsg string) {
	d := time.Duration(timeout) * time.Second
	switch strings.ToLower(typ) {
	case "http":
		return probeHTTP(target, d, expectedStatus)
	case "tcp":
		return probeTCP(target, d)
	case "ping":
		return probePing(target, d)
	default:
		return "UNKNOWN", fmt.Sprintf("unknown check type: %s", typ)
	}
}

func probeHTTP(url string, timeout time.Duration, expectedStatus int) (string, string) {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return "DOWN", err.Error()
	}
	defer resp.Body.Close()
	if expectedStatus > 0 && resp.StatusCode != expectedStatus {
		return "DOWN", fmt.Sprintf("got %d, expected %d", resp.StatusCode, expectedStatus)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		return "UP", ""
	}
	return "DOWN", fmt.Sprintf("status %d", resp.StatusCode)
}

func probeTCP(addr string, timeout time.Duration) (string, string) {
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return "DOWN", err.Error()
	}
	conn.Close()
	return "UP", ""
}

func probePing(host string, timeout time.Duration) (string, string) {
	var cmd *exec.Cmd
	secs := fmt.Sprintf("%d", int(timeout.Seconds()))
	if runtime.GOOS == "windows" {
		cmd = exec.Command("ping", "-n", "1", "-w", fmt.Sprintf("%d", int(timeout.Milliseconds())), host)
	} else {
		cmd = exec.Command("ping", "-c", "1", "-W", secs, host)
	}
	if err := cmd.Run(); err != nil {
		return "DOWN", err.Error()
	}
	return "UP", ""
}
