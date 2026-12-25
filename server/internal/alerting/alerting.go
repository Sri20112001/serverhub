// Package alerting runs background loops that detect offline servers and
// metric threshold crossings, maintaining TRIGGERED/RESOLVED state.
package alerting

import (
	"fmt"
	"log"
	"time"

	"serverhub/internal/database"
	"serverhub/internal/events"
	"serverhub/internal/notify"
)

const (
	checkInterval    = 60 * time.Second
	offlineThreshold = 3 * time.Minute
)

type Thresholds struct {
	CPU  float64
	RAM  float64
	Disk float64
}

func StartLoop(db *database.DB, broker *events.Broker, th Thresholds) {
	go func() {
		t := time.NewTicker(checkInterval)
		defer t.Stop()
		for range t.C {
			if err := runChecks(db, broker, th); err != nil {
				log.Printf("alerting: %v", err)
			}
		}
	}()
}

func runChecks(db *database.DB, broker *events.Broker, th Thresholds) error {
	resolveDeletedServers(db)
	open, err := loadOpenAlerts(db)
	if err != nil {
		return fmt.Errorf("load open alerts: %w", err)
	}
	p := &pass{db: db, broker: broker, open: open}
	p.checkOffline()
	p.checkMetricThresholds(th)
	p.checkCustomRules()
	return nil
}

type alertKey struct {
	serverID  uint
	condition string
}

// pass is one run of the checks. The open alerts are read once up front, so
// the database is only written to when an alert actually changes state.
type pass struct {
	db     *database.DB
	broker *events.Broker
	open   map[alertKey]bool
}

func loadOpenAlerts(db *database.DB) (map[alertKey]bool, error) {
	rows, err := db.Query(`
		SELECT server_id, condition FROM alerts
		WHERE status='TRIGGERED' AND server_id IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	open := map[alertKey]bool{}
	for rows.Next() {
		var k alertKey
		if err := rows.Scan(&k.serverID, &k.condition); err != nil {
			return nil, err
		}
		open[k] = true
	}
	return open, rows.Err()
}

// resolveDeletedServers closes alerts whose server has been removed; no later
// sample can ever resolve them.
func resolveDeletedServers(db *database.DB) {
	if _, err := db.Exec(`
		UPDATE alerts SET status='RESOLVED', resolved_at=NOW()
		WHERE status='TRIGGERED' AND server_id IS NOT NULL
		  AND server_id NOT IN (SELECT id FROM managed_servers)`); err != nil {
		log.Printf("alerting: resolve deleted servers: %v", err)
	}
}

func (p *pass) checkOffline() {
	cutoff := time.Now().UTC().Add(-offlineThreshold)
	rows, err := p.db.Query(`
		UPDATE managed_servers SET status='OFFLINE', agent_status='DISCONNECTED', updated_at=NOW()
		WHERE status='ONLINE' AND (last_heartbeat IS NULL OR last_heartbeat < $1)
		RETURNING id, name`, cutoff)
	if err != nil {
		log.Printf("alerting: offline check: %v", err)
		return
	}
	type server struct {
		id   uint
		name string
	}
	var offline []server
	for rows.Next() {
		var s server
		if err := rows.Scan(&s.id, &s.name); err == nil {
			offline = append(offline, s)
		}
	}
	rows.Close()
	for _, s := range offline {
		p.fire(s.id, "offline", 0, "CRITICAL",
			fmt.Sprintf("Server %s is offline (no heartbeat)", s.name))
	}

	rows, err = p.db.Query(`SELECT id FROM managed_servers WHERE status='ONLINE'`)
	if err != nil {
		log.Printf("alerting: online check: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id uint
		if err := rows.Scan(&id); err == nil {
			p.resolve(id, "offline")
		}
	}
}

func (p *pass) checkMetricThresholds(th Thresholds) {
	rows, err := p.db.Query(`
		SELECT s.id, m.cpu_usage, m.memory_usage, m.disk_usage
		FROM managed_servers s
		CROSS JOIN LATERAL (
			SELECT cpu_usage, memory_usage, disk_usage FROM server_metrics
			WHERE server_id = s.id ORDER BY timestamp DESC LIMIT 1
		) m`)
	if err != nil {
		log.Printf("alerting: metric thresholds: %v", err)
		return
	}
	defer rows.Close()

	type check struct {
		condition string
		value     float64
		threshold float64
		severity  string
	}

	for rows.Next() {
		var sid uint
		var cpu, mem, disk float64
		if err := rows.Scan(&sid, &cpu, &mem, &disk); err != nil {
			continue
		}
		checks := []check{
			{"cpu_high", cpu, th.CPU, "WARNING"},
			{"ram_high", mem, th.RAM, "WARNING"},
			{"disk_high", disk, th.Disk, "CRITICAL"},
		}
		for _, ch := range checks {
			if ch.threshold <= 0 {
				continue
			}
			if ch.value > ch.threshold {
				msg := fmt.Sprintf("%s reached %.1f%% (threshold %.0f%%)", ch.condition, ch.value, ch.threshold)
				p.fire(sid, ch.condition, ch.threshold, ch.severity, msg)
			} else {
				p.resolve(sid, ch.condition)
			}
		}
	}
}

// fire opens an alert unless the same one is already open.
func (p *pass) fire(serverID uint, condition string, threshold float64, severity, message string) {
	key := alertKey{serverID, condition}
	if p.open[key] {
		return
	}
	_, err := p.db.Exec(`
		INSERT INTO alerts (server_id,condition,threshold,severity,status,message,triggered_at)
		VALUES ($1,$2,$3,$4,'TRIGGERED',$5,NOW())`,
		serverID, condition, threshold, severity, message)
	if err != nil {
		return
	}
	p.open[key] = true
	title := severity + ": " + message
	NotifyAllUsers(p.db, &serverID, title, message, "alert")
	// External channels (Telegram/email/push) fan out only when the admin
	// enabled them in notification settings; per-event toggles still apply.
	notify.Send(p.db, notify.EventThreshold, title, message)
	if p.broker != nil {
		p.broker.Publish("alert.triggered", map[string]interface{}{
			"serverId": serverID, "condition": condition, "severity": severity, "message": message,
		})
	}
}

// resolve closes the alert if it is open.
func (p *pass) resolve(serverID uint, condition string) {
	key := alertKey{serverID, condition}
	if !p.open[key] {
		return
	}
	res, err := p.db.Exec(`
		UPDATE alerts SET status='RESOLVED', resolved_at=NOW()
		WHERE server_id=$1 AND condition=$2 AND status='TRIGGERED'`,
		serverID, condition)
	if err != nil {
		return
	}
	delete(p.open, key)
	if n, _ := res.RowsAffected(); n > 0 && p.broker != nil {
		p.broker.Publish("alert.resolved", map[string]interface{}{
			"serverId": serverID, "condition": condition,
		})
	}
}

// NotifyAllUsers adds an in-app notification for every user.
func NotifyAllUsers(db *database.DB, serverID *uint, title, body, category string) {
	_, _ = db.Exec(`
		INSERT INTO in_app_notifications (username,title,body,category,read,server_id,created_at)
		SELECT username,$1,$2,$3,false,$4,NOW() FROM users`,
		title, body, category, serverID)
}
