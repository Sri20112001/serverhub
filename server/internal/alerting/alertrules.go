package alerting

import (
	"fmt"
	"log"
)

// Custom alert rules (alert_rules table) evaluated on every check pass.
// Rule firings reuse fire/resolve, so the TRIGGERED/RESOLVED state
// machine, in-app notifications, external channels, and SSE events all flow
// exactly like the built-in threshold alerts.

// ruleCondition keys rule-fired alerts so each rule tracks its own state
// independently of the built-in cpu_high/ram_high/disk_high/offline ones.
func ruleCondition(ruleID uint) string {
	return fmt.Sprintf("rule:%d", ruleID)
}

// breached reports whether every sample in the window breaches threshold
// under operator, given the window's lowest and highest value. A rule with
// ForSec == 0 has a window of just the latest sample. Judging stored samples
// makes the check restart-safe (no in-memory breach timers to lose on reboot).
func breached(low, high float64, operator string, threshold float64) bool {
	if operator == "below" {
		return high < threshold
	}
	return low > threshold
}

// checkCustomRules evaluates every enabled rule against every server it
// applies to in one query.
func (p *pass) checkCustomRules() {
	rows, err := p.db.Query(`
		SELECT r.id, s.id, r.name, r.metric, r.operator, r.threshold, r.severity, r.for_sec,
		       w.low, w.high, w.latest
		FROM alert_rules r
		JOIN managed_servers s ON r.server_id IS NULL OR s.id = r.server_id
		CROSS JOIN LATERAL (
			SELECT MIN(value) AS low, MAX(value) AS high,
			       (ARRAY_AGG(value ORDER BY timestamp DESC))[1] AS latest
			FROM (
				SELECT timestamp, CASE r.metric WHEN 'cpu' THEN cpu_usage
				                                WHEN 'memory' THEN memory_usage
				                                ELSE disk_usage END AS value
				FROM server_metrics
				WHERE server_id = s.id
				  AND timestamp >= CASE WHEN r.for_sec > 0
				                        THEN NOW() - r.for_sec * INTERVAL '1 second'
				                        ELSE '-infinity' END
				ORDER BY timestamp DESC
				LIMIT CASE WHEN r.for_sec > 0 THEN NULL ELSE 1 END
			) samples
		) w
		WHERE r.enabled AND r.metric IN ('cpu','memory','disk')
		ORDER BY r.id, s.id`)
	if err != nil {
		log.Printf("alerting: custom rules: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var ruleID, serverID uint
		var name, metric, operator, severity string
		var threshold float64
		var forSec int
		var low, high, latest *float64 // nil when the window has no samples
		if err := rows.Scan(&ruleID, &serverID, &name, &metric, &operator, &threshold,
			&severity, &forSec, &low, &high, &latest); err != nil {
			log.Printf("alerting: scan custom rule: %v", err)
			continue
		}
		if low == nil || !breached(*low, *high, operator, threshold) {
			p.resolve(serverID, ruleCondition(ruleID))
			continue
		}
		window := ""
		if forSec > 0 {
			window = fmt.Sprintf(" for %ds", forSec)
		}
		msg := fmt.Sprintf("%s: %s at %.1f%% (%s %.1f%%%s)",
			name, metric, *latest, operator, threshold, window)
		p.fire(serverID, ruleCondition(ruleID), threshold, severity, msg)
	}
}
