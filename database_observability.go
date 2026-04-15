package main

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/squadlogic/squadlogic/internal/config"
	"github.com/squadlogic/squadlogic/internal/dbdrivers"
	"github.com/squadlogic/squadlogic/internal/discovery"
)

type dbObservabilityMetrics struct {
	TotalSessions             int     `json:"total_sessions"`
	ActiveSessions            int     `json:"active_sessions"`
	IdleSessions              int     `json:"idle_sessions"`
	WaitingSessions           int     `json:"waiting_sessions"`
	IdleInTransactionSessions int     `json:"idle_in_transaction_sessions"`
	LongRunningSessions       int     `json:"long_running_sessions"`
	MaxQueryAgeSec            int64   `json:"max_query_age_sec"`
	AvgQueryAgeSec            float64 `json:"avg_query_age_sec"`
	Health                    string  `json:"health"`
}

type dbObservabilitySnapshot struct {
	Name                 string                   `json:"name"`
	Driver               string                   `json:"driver"`
	Host                 string                   `json:"host"`
	Database             string                   `json:"database"`
	GeneratedAt          string                   `json:"generated_at"`
	Metrics              dbObservabilityMetrics   `json:"metrics"`
	Sessions             []map[string]interface{} `json:"sessions"`
	Performance          map[string]interface{}   `json:"performance"`
	SlowQueries          []map[string]interface{} `json:"slow_queries"`
	Anomalies            []map[string]interface{} `json:"anomalies"`
	Incidents            []map[string]interface{} `json:"incidents"`
	ConnectionMap        map[string]interface{}   `json:"connection_map"`
	ConnectionMapGrouped map[string]interface{}   `json:"connection_map_grouped"`
	Warnings             []string                 `json:"warnings,omitempty"`
	Error                string                   `json:"error,omitempty"`
}

func (a *App) GetDatabaseObservability(connName string) (map[string]interface{}, error) {
	if a.cfg == nil {
		return nil, fmt.Errorf("config not initialized")
	}

	connections := a.cfg.Database.Connections
	if connName != "" {
		connections = nil
		for _, conn := range a.cfg.Database.Connections {
			if conn.Name == connName {
				connections = append(connections, conn)
				break
			}
		}
		if len(connections) == 0 {
			return nil, fmt.Errorf("connection %q not found", connName)
		}
	}

	snapshots := make([]dbObservabilitySnapshot, 0, len(connections))
	summary := dbObservabilityMetrics{}
	totalIncidents := 0
	totalAnomalies := 0

	for _, conn := range connections {
		snap := a.collectDatabaseObservability(conn)
		snapshots = append(snapshots, snap)
		summary.TotalSessions += snap.Metrics.TotalSessions
		summary.ActiveSessions += snap.Metrics.ActiveSessions
		summary.IdleSessions += snap.Metrics.IdleSessions
		summary.WaitingSessions += snap.Metrics.WaitingSessions
		summary.IdleInTransactionSessions += snap.Metrics.IdleInTransactionSessions
		summary.LongRunningSessions += snap.Metrics.LongRunningSessions
		if snap.Metrics.MaxQueryAgeSec > summary.MaxQueryAgeSec {
			summary.MaxQueryAgeSec = snap.Metrics.MaxQueryAgeSec
		}
		totalIncidents += len(snap.Incidents)
		totalAnomalies += len(snap.Anomalies)
	}

	if len(snapshots) > 0 {
		var totalAvg float64
		for _, snap := range snapshots {
			totalAvg += snap.Metrics.AvgQueryAgeSec
		}
		summary.AvgQueryAgeSec = totalAvg / float64(len(snapshots))
	}
	summary.Health = dbHealthFromSummary(summary, totalIncidents)

	result := map[string]interface{}{
		"generated_at":         time.Now().Format(time.RFC3339),
		"requested_connection": connName,
		"summary":              summary,
		"incident_count":       totalIncidents,
		"anomaly_count":        totalAnomalies,
		"connections":          snapshots,
	}
	return result, nil
}

func (a *App) collectDatabaseObservability(conn config.DBConnection) dbObservabilitySnapshot {
	snap := dbObservabilitySnapshot{
		Name:        conn.Name,
		Driver:      conn.Driver,
		Host:        conn.Host,
		Database:    conn.Database,
		GeneratedAt: time.Now().Format(time.RFC3339),
		Performance: map[string]interface{}{},
	}

	db, info, err := a.chatDBOpenConn(conn.Name)
	if err != nil {
		snap.Error = err.Error()
		snap.Anomalies = []map[string]interface{}{dbAnomaly(conn.Name, "critical", "connection_error", err.Error(), "Verify the database connection settings and credentials.")}
		snap.Incidents = []map[string]interface{}{dbIncident(conn.Name, "critical", "Database connection failed", err.Error())}
		snap.Metrics.Health = "critical"
		snap.ConnectionMap = a.buildDBConnectionMap(conn, nil, dbdrivers.DriverInfo{}, nil)
		snap.ConnectionMapGrouped = buildDBConnectionMapGrouped(conn, nil)
		return snap
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(a.ctx, 8*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		snap.Error = err.Error()
		snap.Anomalies = []map[string]interface{}{dbAnomaly(conn.Name, "critical", "ping_failed", err.Error(), "Confirm the database is reachable and accepting connections.")}
		snap.Incidents = []map[string]interface{}{dbIncident(conn.Name, "critical", "Database ping failed", err.Error())}
		snap.Metrics.Health = "critical"
		snap.ConnectionMap = a.buildDBConnectionMap(conn, nil, dbdrivers.DriverInfo{}, nil)
		snap.ConnectionMapGrouped = buildDBConnectionMapGrouped(conn, nil)
		return snap
	}

	sessions, performance, warnings, err := queryDBObservability(ctx, db, info, conn.Driver)
	if err != nil {
		snap.Error = err.Error()
		snap.Warnings = append(snap.Warnings, err.Error())
	}
	snap.Sessions = sessions
	snap.Performance = performance
	snap.Warnings = append(snap.Warnings, warnings...)
	snap.Metrics = summarizeDBSessions(sessions)
	snap.Anomalies, snap.Incidents = evaluateDBObservability(conn.Name, sessions, snap.Metrics, performance, snap.Warnings)
	snap.SlowQueries = querySlowQueries(ctx, db, conn.Driver)
	snap.ConnectionMap = a.buildDBConnectionMap(conn, db, info, sessions)
	snap.ConnectionMapGrouped = buildDBConnectionMapGrouped(conn, sessions)
	if snap.Metrics.Health == "" {
		snap.Metrics.Health = dbHealthFromSummary(snap.Metrics, len(snap.Incidents))
	}
	return snap
}

func queryDBObservability(ctx context.Context, db *sql.DB, info dbdrivers.DriverInfo, driver string) ([]map[string]interface{}, map[string]interface{}, []string, error) {
	var warnings []string
	sessionsQuery, perfQuery, supported := dbObservabilityQueries(driver)
	if !supported {
		warnings = append(warnings, fmt.Sprintf("Observability is not supported for driver %q yet", driver))
		return nil, map[string]interface{}{"supported": false}, warnings, nil
	}

	sessions, err := queryRows(ctx, db, sessionsQuery)
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("Session snapshot unavailable: %v", err))
		sessions = nil
	}
	enrichSessionRows(driver, sessions)

	if driver == "mysql" {
		enrichMySQLQueryText(ctx, db, sessions)
	}

	perf := map[string]interface{}{"supported": true}
	if perfQuery != "" {
		rows, err := queryRows(ctx, db, perfQuery)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("Performance snapshot unavailable: %v", err))
		} else if len(rows) > 0 {
			for key, value := range rows[0] {
				perf[key] = value
			}
		}
	}
	perf["top_queries"] = topQuerySessions(sessions)
	return sessions, perf, warnings, nil
}

func dbObservabilityQueries(driver string) (string, string, bool) {
	switch driver {
	case "postgres":
		return `SELECT
			pid::text AS session_id,
			COALESCE(usename, '') AS username,
			COALESCE(application_name, '') AS application_name,
			COALESCE(client_addr::text, 'local') AS client_address,
			COALESCE(datname, current_database()) AS database_name,
			COALESCE(state, '') AS state,
			COALESCE(wait_event_type, '') AS wait_event_type,
			COALESCE(wait_event, '') AS wait_event,
			COALESCE(EXTRACT(EPOCH FROM (now() - backend_start))::bigint, 0) AS session_age_sec,
			COALESCE(EXTRACT(EPOCH FROM (now() - query_start))::bigint, 0) AS query_age_sec,
			CASE WHEN state = 'idle in transaction' THEN 1 ELSE 0 END AS idle_in_tx,
			LEFT(regexp_replace(COALESCE(query, ''), '\\s+', ' ', 'g'), 4000) AS current_query
		FROM pg_stat_activity
		WHERE pid <> pg_backend_pid()
		ORDER BY CASE WHEN state = 'active' THEN 0 WHEN state = 'idle in transaction' THEN 1 ELSE 2 END, query_age_sec DESC
		LIMIT 200`, `SELECT
			numbackends::bigint AS open_connections,
			xact_commit::bigint AS commits,
			xact_rollback::bigint AS rollbacks,
			blks_read::bigint AS blocks_read,
			blks_hit::bigint AS blocks_hit,
			deadlocks::bigint AS deadlocks,
			temp_files::bigint AS temp_files,
			COALESCE(temp_bytes::bigint, 0) AS temp_bytes,
			COALESCE(EXTRACT(EPOCH FROM stats_reset)::bigint, 0) AS stats_reset_epoch
		FROM pg_stat_database
		WHERE datname = current_database()`, true
	case "mysql":
		return `SELECT
			CAST(p.ID AS CHAR) AS session_id,
			COALESCE(p.USER, '') AS username,
			'' AS application_name,
			COALESCE(p.HOST, '') AS client_address,
			COALESCE(p.DB, DATABASE(), '') AS database_name,
			COALESCE(p.COMMAND, '') AS state,
			COALESCE(p.STATE, '') AS wait_event_type,
			'' AS wait_event,
			COALESCE(p.TIME, 0) AS session_age_sec,
			CASE WHEN p.COMMAND = 'Sleep' THEN 0 ELSE COALESCE(p.TIME, 0) END AS query_age_sec,
			0 AS idle_in_tx,
			LEFT(COALESCE(p.INFO, ''), 4000) AS current_query
		FROM information_schema.PROCESSLIST p
		WHERE p.ID <> CONNECTION_ID()
		ORDER BY CASE WHEN p.COMMAND = 'Sleep' THEN 1 ELSE 0 END, p.TIME DESC
		LIMIT 200`, `SELECT
			COUNT(*) AS open_connections,
			SUM(CASE WHEN COMMAND <> 'Sleep' THEN 1 ELSE 0 END) AS active_sessions,
			SUM(CASE WHEN COALESCE(STATE, '') LIKE 'Waiting%%' THEN 1 ELSE 0 END) AS waiting_sessions,
			SUM(CASE WHEN COMMAND <> 'Sleep' AND TIME >= 60 THEN 1 ELSE 0 END) AS long_running_sessions,
			COALESCE(MAX(CASE WHEN COMMAND <> 'Sleep' THEN TIME ELSE 0 END), 0) AS max_query_age_sec
		FROM information_schema.PROCESSLIST`, true
	case "oracle":
		return `SELECT
			TO_CHAR(s.sid) || ',' || TO_CHAR(s.serial#) AS session_id,
			COALESCE(s.username, '') AS username,
			COALESCE(s.program, '') AS application_name,
			COALESCE(s.machine, '') AS client_address,
			COALESCE(s.schemaname, '') AS database_name,
			COALESCE(s.status, '') AS state,
			COALESCE(s.event, '') AS wait_event_type,
			COALESCE(s.state, '') AS wait_event,
			COALESCE(s.last_call_et, 0) AS session_age_sec,
			CASE WHEN s.status = 'ACTIVE' THEN COALESCE(s.last_call_et, 0) ELSE 0 END AS query_age_sec,
			0 AS idle_in_tx,
			COALESCE(q.sql_text, '') AS current_query,
			COALESCE(s.sql_id, '') AS sql_id
		FROM v$session s
		LEFT JOIN v$sql q ON s.sql_id = q.sql_id AND q.child_number = 0
		WHERE s.type = 'USER' AND s.audsid <> USERENV('SESSIONID')
		ORDER BY s.last_call_et DESC FETCH FIRST 200 ROWS ONLY`, `SELECT
			COUNT(*) AS open_connections,
			SUM(CASE WHEN status = 'ACTIVE' THEN 1 ELSE 0 END) AS active_sessions,
			SUM(CASE WHEN status = 'ACTIVE' AND last_call_et >= 60 THEN 1 ELSE 0 END) AS long_running_sessions,
			MAX(COALESCE(CASE WHEN status = 'ACTIVE' THEN last_call_et ELSE 0 END, 0)) AS max_query_age_sec
		FROM v$session
		WHERE type = 'USER'`, true
	default:
		return "", "", false
	}
}

func queryRows(ctx context.Context, db *sql.DB, query string, args ...interface{}) ([]map[string]interface{}, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := make([]map[string]interface{}, 0)
	for rows.Next() {
		vals := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(map[string]interface{}, len(cols))
		for i, col := range cols {
			row[strings.ToLower(col)] = normalizeDBValue(vals[i])
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func normalizeDBValue(v interface{}) interface{} {
	switch val := v.(type) {
	case []byte:
		return string(val)
	case time.Time:
		return val.Format(time.RFC3339)
	default:
		return val
	}
}

func enrichSessionRows(driver string, rows []map[string]interface{}) {
	userSubnets := map[string]map[string]struct{}{}
	for _, row := range rows {
		state := strings.ToLower(asString(row["state"]))
		if driver == "mysql" {
			if state == "sleep" {
				row["state"] = "idle"
			} else if state != "" {
				row["state"] = "active"
			}
		}
		if driver == "oracle" {
			s := strings.ToUpper(asString(row["state"]))
			if s == "INACTIVE" || s == "KILLED" || s == "SNIPED" {
				row["state"] = "idle"
			} else if s == "ACTIVE" {
				row["state"] = "active"
			}
		}
		if _, ok := row["database_name"]; !ok {
			row["database_name"] = ""
		}
		if _, ok := row["application_name"]; !ok {
			row["application_name"] = ""
		}
		clientAddress := asString(row["client_address"])
		clientIP := extractClientIP(clientAddress)
		subnet := subnetForIP(clientIP)
		row["client_ip"] = clientIP
		row["subnet"] = subnet
		row["subnet_alert"] = false
		if user := asString(row["username"]); user != "" && subnet != "" {
			if _, ok := userSubnets[user]; !ok {
				userSubnets[user] = map[string]struct{}{}
			}
			userSubnets[user][subnet] = struct{}{}
		}
	}
	for _, row := range rows {
		user := asString(row["username"])
		subnet := asString(row["subnet"])
		if user == "" || subnet == "" {
			continue
		}
		if len(userSubnets[user]) > 1 {
			row["subnet_alert"] = true
			row["subnet_count"] = len(userSubnets[user])
			row["subnet_alert_reason"] = fmt.Sprintf("User %s appears from %d different subnets", user, len(userSubnets[user]))
		}
	}
}

// enrichMySQLQueryText queries performance_schema to fill in current_query for sessions
// that have no INFO (e.g. Sleep sessions) using the last executed statement per thread.
func enrichMySQLQueryText(ctx context.Context, db *sql.DB, sessions []map[string]interface{}) {
	if len(sessions) == 0 {
		return
	}
	// Build a set of session IDs that need query text
	needsQuery := map[string]*map[string]interface{}{}
	for i, row := range sessions {
		qt := strings.TrimSpace(asString(row["current_query"]))
		if qt == "" {
			sid := asString(row["session_id"])
			if sid != "" {
				needsQuery[sid] = &sessions[i]
			}
		}
	}
	if len(needsQuery) == 0 {
		return
	}

	// Query performance_schema for the last executed statement per thread.
	// events_statements_current holds the most recent statement for each thread.
	// Fall back to events_statements_history if current is empty.
	for _, table := range []string{"events_statements_current", "events_statements_history"} {
		if len(needsQuery) == 0 {
			break
		}
		query := fmt.Sprintf(`SELECT
			CAST(t.PROCESSLIST_ID AS CHAR) AS session_id,
			LEFT(COALESCE(e.SQL_TEXT, ''), 4000) AS last_query,
			ROUND(e.TIMER_WAIT / 1000000000, 1) AS last_query_ms
		FROM performance_schema.%s e
		JOIN performance_schema.threads t ON e.THREAD_ID = t.THREAD_ID
		WHERE t.PROCESSLIST_ID IS NOT NULL
		  AND e.SQL_TEXT IS NOT NULL
		  AND e.SQL_TEXT <> ''
		ORDER BY e.TIMER_START DESC`, table)
		rows, err := queryRows(ctx, db, query)
		if err != nil {
			continue
		}
		seen := map[string]bool{}
		for _, r := range rows {
			sid := asString(r["session_id"])
			if seen[sid] {
				continue
			}
			seen[sid] = true
			if rowPtr, ok := needsQuery[sid]; ok {
				qt := strings.TrimSpace(asString(r["last_query"]))
				if qt != "" {
					(*rowPtr)["current_query"] = qt
					if ms := asFloat64(r["last_query_ms"]); ms > 0 {
						(*rowPtr)["last_query_ms"] = ms
					}
					delete(needsQuery, sid)
				}
			}
		}
	}
}

func summarizeDBSessions(rows []map[string]interface{}) dbObservabilityMetrics {
	metrics := dbObservabilityMetrics{Health: "healthy"}
	var totalAge int64
	for _, row := range rows {
		metrics.TotalSessions++
		state := strings.ToLower(asString(row["state"]))
		waitType := strings.ToLower(asString(row["wait_event_type"]))
		queryAge := asInt64(row["query_age_sec"])
		idleInTx := asInt64(row["idle_in_tx"])

		switch {
		case state == "active":
			metrics.ActiveSessions++
		case strings.Contains(state, "idle") || state == "":
			metrics.IdleSessions++
		default:
			metrics.ActiveSessions++
		}

		if waitType != "" && waitType != "client" && waitType != "idle" {
			metrics.WaitingSessions++
		}
		if idleInTx > 0 {
			metrics.IdleInTransactionSessions++
		}
		if queryAge >= 60 {
			metrics.LongRunningSessions++
		}
		if queryAge > metrics.MaxQueryAgeSec {
			metrics.MaxQueryAgeSec = queryAge
		}
		totalAge += queryAge
	}
	if metrics.TotalSessions > 0 {
		metrics.AvgQueryAgeSec = float64(totalAge) / float64(metrics.TotalSessions)
	}
	return metrics
}

func evaluateDBObservability(connName string, sessions []map[string]interface{}, metrics dbObservabilityMetrics, perf map[string]interface{}, warnings []string) ([]map[string]interface{}, []map[string]interface{}) {
	anomalies := make([]map[string]interface{}, 0)
	incidents := make([]map[string]interface{}, 0)
	add := func(severity, code, title, detail, recommendation string, extras map[string]interface{}) {
		anomaly := dbAnomaly(connName, severity, code, detail, recommendation)
		anomaly["title"] = title
		for key, value := range extras {
			anomaly[key] = value
		}
		anomalies = append(anomalies, anomaly)
		if severity == "warning" || severity == "critical" {
			incident := dbIncident(connName, severity, title, detail)
			for key, value := range extras {
				incident[key] = value
			}
			incidents = append(incidents, incident)
		}
	}

	for _, warning := range warnings {
		add("warning", "snapshot_warning", "Observability snapshot warning", warning, "Review permissions or database system views availability.", nil)
	}
	if metrics.WaitingSessions > 0 {
		add("warning", "waiting_sessions", "Waiting sessions detected", fmt.Sprintf("%d sessions are waiting on locks or resources.", metrics.WaitingSessions), "Investigate blockers and lock contention.", map[string]interface{}{"affected_sessions": issueSessionDetails(sessions, func(row map[string]interface{}) bool {
			waitType := strings.ToLower(asString(row["wait_event_type"]))
			return waitType != "" && waitType != "client" && waitType != "idle"
		})})
	}
	if metrics.IdleInTransactionSessions > 0 {
		add("warning", "idle_in_transaction", "Idle in transaction sessions", fmt.Sprintf("%d sessions are idle in transaction.", metrics.IdleInTransactionSessions), "Close or commit abandoned transactions to avoid bloat and locks.", map[string]interface{}{"affected_sessions": issueSessionDetails(sessions, func(row map[string]interface{}) bool {
			return asInt64(row["idle_in_tx"]) > 0
		})})
	}
	if metrics.LongRunningSessions > 0 {
		sev := "warning"
		if metrics.MaxQueryAgeSec >= 300 {
			sev = "critical"
		}
		add(sev, "long_running_queries", "Long-running queries detected", fmt.Sprintf("%d sessions are running longer than 60 seconds. Max age: %ds.", metrics.LongRunningSessions, metrics.MaxQueryAgeSec), "Review query plans, indexes, and blocking chains.", map[string]interface{}{"affected_sessions": issueSessionDetails(sessions, func(row map[string]interface{}) bool {
			return asInt64(row["query_age_sec"]) >= 60
		})})
	}
	if metrics.TotalSessions >= 40 {
		sev := "warning"
		if metrics.TotalSessions >= 80 {
			sev = "critical"
		}
		add(sev, "high_connection_count", "High connection count", fmt.Sprintf("%d open sessions detected.", metrics.TotalSessions), "Check connection pooling and session leaks.", map[string]interface{}{"affected_sessions": issueSessionDetails(topQuerySessions(sessions), func(row map[string]interface{}) bool {
			return true
		})})
	}
	if deadlocks := asInt64(perf["deadlocks"]); deadlocks > 0 {
		add("critical", "deadlocks", "Deadlocks detected", fmt.Sprintf("Database reports %d deadlocks since the last stats reset.", deadlocks), "Inspect conflicting transactions and add retry logic if needed.", map[string]interface{}{"affected_sessions": issueSessionDetails(topQuerySessions(sessions), func(row map[string]interface{}) bool {
			return true
		})})
	}
	for _, issue := range subnetIssues(sessions) {
		severity := "warning"
		if asInt64(issue["subnet_count"]) >= 3 {
			severity = "critical"
		}
		username := asString(issue["username"])
		add(severity, "multi_subnet_user", "Same DB user active from multiple subnets", asString(issue["detail"]), "Confirm whether this spread is expected or indicates credential sharing or compromise.", map[string]interface{}{"affected_sessions": issueSessionDetails(sessions, func(row map[string]interface{}) bool {
			return asString(row["username"]) == username
		})})
	}
	metrics.Health = dbHealthFromSummary(metrics, len(incidents))
	return anomalies, incidents
}

func issueSessionDetails(rows []map[string]interface{}, include func(map[string]interface{}) bool) []map[string]interface{} {
	details := make([]map[string]interface{}, 0)
	for _, row := range rows {
		if include != nil && !include(row) {
			continue
		}
		queryText := strings.TrimSpace(asString(row["current_query"]))
		details = append(details, map[string]interface{}{
			"session_id":        asString(row["session_id"]),
			"username":          asString(row["username"]),
			"database_name":     asString(row["database_name"]),
			"state":             asString(row["state"]),
			"query_age_sec":     asInt64(row["query_age_sec"]),
			"wait_event_type":   asString(row["wait_event_type"]),
			"wait_event":        asString(row["wait_event"]),
			"application_name":  asString(row["application_name"]),
			"client_address":    asString(row["client_address"]),
			"client_ip":         asString(row["client_ip"]),
			"subnet":            asString(row["subnet"]),
			"current_query":     queryText,
			"has_query_details": queryText != "",
		})
		if len(details) >= 8 {
			break
		}
	}
	return details
}

func subnetIssues(rows []map[string]interface{}) []map[string]interface{} {
	issues := make([]map[string]interface{}, 0)
	seen := map[string]bool{}
	for _, row := range rows {
		flagged, _ := row["subnet_alert"].(bool)
		if !flagged {
			continue
		}
		user := asString(row["username"])
		if user == "" || seen[user] {
			continue
		}
		seen[user] = true
		issues = append(issues, map[string]interface{}{
			"username":     user,
			"subnet_count": asInt64(row["subnet_count"]),
			"detail":       asString(row["subnet_alert_reason"]),
		})
	}
	return issues
}

func dbHealthFromSummary(metrics dbObservabilityMetrics, incidentCount int) string {
	if incidentCount > 0 || metrics.MaxQueryAgeSec >= 300 || metrics.WaitingSessions >= 3 {
		return "critical"
	}
	if metrics.LongRunningSessions > 0 || metrics.WaitingSessions > 0 || metrics.TotalSessions >= 40 {
		return "warning"
	}
	return "healthy"
}

func dbAnomaly(connName, severity, code, detail, recommendation string) map[string]interface{} {
	return map[string]interface{}{
		"source":         "database",
		"connection":     connName,
		"severity":       severity,
		"code":           code,
		"detail":         detail,
		"recommendation": recommendation,
		"detected_at":    time.Now().Format(time.RFC3339),
	}
}

func dbIncident(connName, severity, title, detail string) map[string]interface{} {
	return map[string]interface{}{
		"source":      "database",
		"connection":  connName,
		"severity":    severity,
		"type":        "database",
		"title":       title,
		"message":     detail,
		"detected_at": time.Now().Format(time.RFC3339),
	}
}

func querySlowQueries(ctx context.Context, db *sql.DB, driver string) []map[string]interface{} {
	var query string
	switch driver {
	case "mysql":
		query = `SELECT
			LEFT(DIGEST_TEXT, 300) AS query_text,
			SCHEMA_NAME AS database_name,
			COUNT_STAR AS calls,
			ROUND(AVG_TIMER_WAIT / 1000000000, 1) AS avg_ms,
			ROUND(MIN_TIMER_WAIT / 1000000000, 1) AS min_ms,
			ROUND(MAX_TIMER_WAIT / 1000000000, 1) AS max_ms,
			SUM_ROWS_SENT AS rows_sent,
			SUM_ROWS_EXAMINED AS rows_examined,
			SUM_NO_INDEX_USED + SUM_NO_GOOD_INDEX_USED AS full_scans,
			LEFT(DIGEST, 32) AS digest,
			LAST_SEEN AS last_seen
		FROM performance_schema.events_statements_summary_by_digest
		WHERE SCHEMA_NAME IS NOT NULL AND DIGEST_TEXT IS NOT NULL
		ORDER BY AVG_TIMER_WAIT DESC
		LIMIT 50`
	case "postgres":
		query = `SELECT
			LEFT(query, 300) AS query_text,
			COALESCE(datname, current_database()) AS database_name,
			calls,
			ROUND((mean_exec_time)::numeric, 1) AS avg_ms,
			ROUND((min_exec_time)::numeric, 1) AS min_ms,
			ROUND((max_exec_time)::numeric, 1) AS max_ms,
			rows AS rows_sent,
			0 AS rows_examined,
			0 AS full_scans,
			LEFT(queryid::text, 32) AS digest,
			NULL AS last_seen
		FROM pg_stat_statements s
		LEFT JOIN pg_database d ON s.dbid = d.oid
		WHERE query NOT LIKE '%pg_stat_statements%'
		ORDER BY mean_exec_time DESC
		LIMIT 50`
	case "oracle":
		query = `SELECT
			SUBSTR(sql_text, 1, 300) AS query_text,
			parsing_schema_name AS database_name,
			executions AS calls,
			ROUND(elapsed_time / GREATEST(executions, 1) / 1000, 1) AS avg_ms,
			0 AS min_ms,
			ROUND(elapsed_time / 1000, 1) AS max_ms,
			rows_processed AS rows_sent,
			disk_reads AS rows_examined,
			CASE WHEN optimizer_mode = 'ALL_ROWS' AND disk_reads > executions * 100 THEN disk_reads ELSE 0 END AS full_scans,
			SUBSTR(sql_id, 1, 32) AS digest,
			TO_CHAR(last_active_time, 'YYYY-MM-DD"T"HH24:MI:SS') AS last_seen
		FROM v$sqlarea
		WHERE parsing_schema_name IS NOT NULL
		  AND sql_text NOT LIKE '%v$sqlarea%'
		  AND executions > 0
		ORDER BY elapsed_time / GREATEST(executions, 1) DESC
		FETCH FIRST 50 ROWS ONLY`
	default:
		return nil
	}

	rows, err := queryRows(ctx, db, query)
	if err != nil {
		return nil
	}

	for _, row := range rows {
		qt := strings.TrimSpace(asString(row["query_text"]))
		op := "OTHER"
		upper := strings.ToUpper(qt)
		for _, prefix := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "CREATE", "ALTER", "DROP", "CALL"} {
			if strings.HasPrefix(upper, prefix) {
				op = prefix
				break
			}
		}
		row["operation"] = op

		avg := asFloat64(row["avg_ms"])
		calls := asInt64(row["calls"])
		scans := asInt64(row["full_scans"])
		risk := "LOW"
		if avg > 500 || scans > 10 {
			risk = "MEDIUM"
		}
		if avg > 2000 || scans > 100 || (avg > 1000 && calls > 50) {
			risk = "HIGH"
		}
		row["risk"] = risk
	}
	return rows
}

func topQuerySessions(rows []map[string]interface{}) []map[string]interface{} {
	copyRows := append([]map[string]interface{}(nil), rows...)
	sort.Slice(copyRows, func(i, j int) bool {
		return asInt64(copyRows[i]["query_age_sec"]) > asInt64(copyRows[j]["query_age_sec"])
	})
	if len(copyRows) > 8 {
		copyRows = copyRows[:8]
	}
	return copyRows
}

func (a *App) buildDBConnectionMap(conn config.DBConnection, db *sql.DB, info dbdrivers.DriverInfo, sessions []map[string]interface{}) map[string]interface{} {
	nodes := make([]map[string]interface{}, 0)
	edges := make([]map[string]interface{}, 0)
	nodeSeen := map[string]bool{}
	edgeSeen := map[string]bool{}

	addNode := func(id, label, nodeType string, extra map[string]interface{}) {
		if id == "" || nodeSeen[id] {
			return
		}
		node := map[string]interface{}{"id": id, "label": label, "type": nodeType}
		for key, value := range extra {
			node[key] = value
		}
		nodes = append(nodes, node)
		nodeSeen[id] = true
	}
	addEdge := func(from, to, label string) {
		if from == "" || to == "" {
			return
		}
		key := from + "->" + to + "|" + label
		if edgeSeen[key] {
			return
		}
		edges = append(edges, map[string]interface{}{"from": from, "to": to, "label": label})
		edgeSeen[key] = true
	}

	databaseID := "db:" + conn.Name
	databaseName := conn.Database
	if databaseName == "" {
		databaseName = conn.Name
	}
	databaseSubtitle := strings.TrimSpace(strings.Join([]string{conn.Driver, strings.TrimSpace(conn.Host)}, " · "))
	databaseMeta := fmt.Sprintf("%d session(s)", len(sessions))
	addNode(databaseID, strings.Join([]string{databaseName, databaseSubtitle, databaseMeta}, "\n"), "database", map[string]interface{}{
		"session_count": len(sessions),
	})

	if len(sessions) > 0 {
		clientCounts := map[string]int{}
		for _, session := range sessions {
			clientKey := asString(session["client_ip"])
			if clientKey == "" {
				clientKey = asString(session["client_address"])
			}
			if clientKey == "" {
				clientKey = "local"
			}
			clientCounts[clientKey]++
		}

		for index, session := range sessions {
			sessionID := asString(session["session_id"])
			if sessionID == "" {
				sessionID = fmt.Sprintf("session-%d", index+1)
			}
			clientAddress := asString(session["client_address"])
			clientIP := asString(session["client_ip"])
			clientKey := clientIP
			if clientKey == "" {
				clientKey = clientAddress
			}
			if clientKey == "" {
				clientKey = "local"
			}
			clientID := "client:" + clientKey
			clientLabel := clientKey
			if clientLabel == "local" {
				clientLabel = "local client"
			}
			addNode(clientID, strings.Join([]string{clientLabel, fmt.Sprintf("%d conn.", clientCounts[clientKey])}, "\n"), "client", map[string]interface{}{
				"connections": clientCounts[clientKey],
			})

			username := asString(session["username"])
			if username == "" {
				username = sessionID
			}
			transport := "TCP/IP"
			if clientKey == "local" {
				transport = "Local socket"
			}
			port := extractClientPort(clientAddress)
			transportLine := transport
			if port != "" {
				transportLine = transport + " · port " + port
			}
			sessionLabelParts := []string{username}
			if clientKey != "local" {
				sessionLabelParts = append(sessionLabelParts, clientKey)
			}
			sessionLabelParts = append(sessionLabelParts, transportLine)
			if state := strings.TrimSpace(asString(session["state"])); state != "" {
				sessionLabelParts = append(sessionLabelParts, "state: "+state)
			}
			sessionNodeID := "session:" + conn.Name + ":" + sessionID
			addNode(sessionNodeID, strings.Join(sessionLabelParts, "\n"), "session", map[string]interface{}{
				"session_id": sessionID,
				"client":     clientKey,
				"state":      asString(session["state"]),
			})
			addEdge(clientID, sessionNodeID, transportLine)
			addEdge(sessionNodeID, databaseID, "to DB")
		}

		return map[string]interface{}{
			"nodes": nodes,
			"edges": edges,
		}
	}

	connectionID := "conn:" + conn.Name
	addNode(connectionID, conn.Name, "connection", nil)
	addEdge(connectionID, databaseID, "database")

	if conn.Host != "" {
		hostID := "host:" + conn.Host
		addNode(hostID, conn.Host, "host", nil)
		addEdge(connectionID, hostID, "host")
		addEdge(hostID, databaseID, "connects")
	}

	for _, sess := range a.ChatListSessions() {
		if sess == nil || sess.Context == nil || sess.Context["db_connection"] != conn.Name {
			continue
		}
		sID := "chat:" + sess.ID
		title := sess.Title
		if title == "" {
			title = "Chat Session"
		}
		addNode(sID, title, "chat_session", nil)
		addEdge(sID, connectionID, "context")
	}

	for _, env := range a.cfg.Environments {
		if envReferencesDB(env, conn) {
			eID := "env:" + env.Name
			addNode(eID, env.Name, "environment", nil)
			addEdge(eID, connectionID, "uses")
		}
	}

	if db != nil {
		schemas, err := discovery.ListSchemas(a.ctx, db, info)
		if err == nil {
			if len(schemas) > 6 {
				schemas = schemas[:6]
			}
			for _, schema := range schemas {
				schemaID := "schema:" + conn.Name + ":" + schema
				addNode(schemaID, schema, "schema", nil)
				addEdge(databaseID, schemaID, "schema")
				tables, tblErr := discovery.ListTables(a.ctx, db, info, schema)
				if tblErr == nil {
					if len(tables) > 6 {
						tables = tables[:6]
					}
					for _, table := range tables {
						tableID := "table:" + conn.Name + ":" + schema + ":" + table
						addNode(tableID, table, "table", nil)
						addEdge(schemaID, tableID, "table")
					}
				}
			}
		}
	}

	return map[string]interface{}{
		"nodes": nodes,
		"edges": edges,
	}
}

func extractClientPort(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "local" {
		return ""
	}
	if _, port, err := net.SplitHostPort(raw); err == nil {
		return strings.TrimSpace(port)
	}
	if strings.Count(raw, ":") == 1 {
		parts := strings.Split(raw, ":")
		if len(parts) == 2 {
			return strings.TrimSpace(parts[1])
		}
	}
	return ""
}

// buildDBConnectionMapGrouped creates a simplified CLIENT → DATABASE topology
// where sessions are grouped by client IP into summary nodes.
func buildDBConnectionMapGrouped(conn config.DBConnection, sessions []map[string]interface{}) map[string]interface{} {
	nodes := make([]map[string]interface{}, 0)
	edges := make([]map[string]interface{}, 0)

	databaseID := "db:" + conn.Name
	databaseName := conn.Database
	if databaseName == "" {
		databaseName = conn.Name
	}
	subtitle := strings.TrimSpace(strings.Join([]string{conn.Driver, strings.TrimSpace(conn.Host)}, " · "))
	meta := fmt.Sprintf("%d session(s)", len(sessions))
	nodes = append(nodes, map[string]interface{}{
		"id":    databaseID,
		"label": strings.Join([]string{databaseName, subtitle, meta}, "\n"),
		"type":  "database",
	})

	if len(sessions) == 0 {
		return map[string]interface{}{"nodes": nodes, "edges": edges}
	}

	type clientGroup struct {
		ip       string
		count    int
		users    map[string]bool
		states   map[string]int
		dbNames  map[string]bool
	}
	groups := map[string]*clientGroup{}
	var groupOrder []string

	for _, sess := range sessions {
		clientKey := asString(sess["client_ip"])
		if clientKey == "" {
			clientKey = asString(sess["client_address"])
		}
		if clientKey == "" {
			clientKey = "local"
		}
		// strip port from address for grouping
		if h, _, err := net.SplitHostPort(clientKey); err == nil {
			clientKey = h
		}
		g, ok := groups[clientKey]
		if !ok {
			g = &clientGroup{ip: clientKey, users: map[string]bool{}, states: map[string]int{}, dbNames: map[string]bool{}}
			groups[clientKey] = g
			groupOrder = append(groupOrder, clientKey)
		}
		g.count++
		if u := asString(sess["username"]); u != "" {
			g.users[u] = true
		}
		if s := asString(sess["state"]); s != "" {
			g.states[s]++
		}
		if d := asString(sess["database_name"]); d != "" {
			g.dbNames[d] = true
		}
	}

	for _, key := range groupOrder {
		g := groups[key]
		clientID := "client:" + key
		label := key
		if label == "local" {
			label = "local client"
		}
		userList := make([]string, 0, len(g.users))
		for u := range g.users {
			userList = append(userList, u)
		}
		sort.Strings(userList)
		stateInfo := make([]string, 0)
		for s, c := range g.states {
			stateInfo = append(stateInfo, fmt.Sprintf("%s: %d", s, c))
		}
		sort.Strings(stateInfo)

		lines := []string{label}
		lines = append(lines, fmt.Sprintf("%d session(s)", g.count))
		if len(userList) > 0 {
			userSummary := strings.Join(userList, ", ")
			if len(userSummary) > 40 {
				userSummary = userSummary[:38] + "…"
			}
			lines = append(lines, "users: "+userSummary)
		}
		if len(stateInfo) > 0 {
			lines = append(lines, strings.Join(stateInfo, ", "))
		}

		nodes = append(nodes, map[string]interface{}{
			"id":         clientID,
			"label":      strings.Join(lines, "\n"),
			"type":       "client",
			"sessions":   g.count,
		})
		edgeLabel := fmt.Sprintf("%d session(s)", g.count)
		edges = append(edges, map[string]interface{}{"from": clientID, "to": databaseID, "label": edgeLabel})
	}

	return map[string]interface{}{"nodes": nodes, "edges": edges}
}

func envReferencesDB(env config.EnvConfig, conn config.DBConnection) bool {
	for _, cred := range env.Credentials {
		if strings.Contains(strings.ToLower(cred), strings.ToLower(conn.Name)) {
			return true
		}
	}
	for _, value := range env.Variables {
		lower := strings.ToLower(value)
		if strings.Contains(lower, strings.ToLower(conn.Name)) || (conn.Host != "" && strings.Contains(lower, strings.ToLower(conn.Host))) || (conn.Database != "" && strings.Contains(lower, strings.ToLower(conn.Database))) {
			return true
		}
	}
	return false
}

func asString(v interface{}) string {
	switch val := v.(type) {
	case string:
		return val
	case nil:
		return ""
	default:
		return fmt.Sprint(val)
	}
}

func asInt64(v interface{}) int64 {
	switch val := v.(type) {
	case int:
		return int64(val)
	case int32:
		return int64(val)
	case int64:
		return val
	case float32:
		return int64(val)
	case float64:
		return int64(val)
	case []byte:
		i, _ := strconv.ParseInt(string(val), 10, 64)
		return i
	case string:
		i, _ := strconv.ParseInt(val, 10, 64)
		return i
	default:
		i, _ := strconv.ParseInt(fmt.Sprint(val), 10, 64)
		return i
	}
}

func asFloat64(v interface{}) float64 {
	switch val := v.(type) {
	case float64:
		return val
	case float32:
		return float64(val)
	case int:
		return float64(val)
	case int64:
		return float64(val)
	case []byte:
		f, _ := strconv.ParseFloat(string(val), 64)
		return f
	case string:
		f, _ := strconv.ParseFloat(val, 64)
		return f
	default:
		f, _ := strconv.ParseFloat(fmt.Sprint(val), 64)
		return f
	}
}

func extractClientIP(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "local" {
		return ""
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		return strings.Trim(host, "[]")
	}
	if strings.Count(raw, ":") == 1 {
		parts := strings.Split(raw, ":")
		if net.ParseIP(parts[0]) != nil {
			return parts[0]
		}
	}
	return strings.Trim(raw, "[]")
}

func subnetForIP(raw string) string {
	ip := net.ParseIP(raw)
	if ip == nil {
		return ""
	}
	if ipv4 := ip.To4(); ipv4 != nil {
		return fmt.Sprintf("%d.%d.%d.0/24", ipv4[0], ipv4[1], ipv4[2])
	}
	masked := ip.Mask(net.CIDRMask(64, 128))
	return masked.String() + "/64"
}
