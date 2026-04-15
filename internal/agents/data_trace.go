package agents

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
	"github.com/squadlogic/squadlogic/internal/dbdrivers"
)

// DataTrace performs SQL database verification and data integrity checks.
// Supports: PostgreSQL, MySQL, Oracle, SQLite (and MSSQL when driver is available).
type DataTrace struct {
	BaseAgent
}

// NewDataTrace creates a DataTrace agent.
func NewDataTrace(eventBus *core.EventBus, deps *Deps) *DataTrace {
	return &DataTrace{
		BaseAgent: NewBaseAgent(
			"DataTrace",
			"SQL database verification: query, ping, tables, schema, compare, migration check (PostgreSQL, MySQL, Oracle, SQLite)",
			[]string{"sql_query", "schema_validation", "data_compare", "migration_check"},
			eventBus,
			deps,
		),
	}
}

func (d *DataTrace) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	d.setStatus(core.AgentStatusRunning)
	defer d.setStatus(core.AgentStatusIdle)

	query, _ := job.Params["query"].(string)
	connRef, _ := job.Params["connection_ref"].(string)
	driver, _ := job.Params["driver"].(string)
	dsn, _ := job.Params["dsn"].(string)
	action, _ := job.Params["action"].(string)

	if action == "" {
		action = "query"
	}

	// Resolve connection from config or vault
	if dsn == "" && connRef != "" && d.deps.CredStore != nil {
		val, err := d.deps.CredStore.Get(connRef, "data_trace")
		if err == nil {
			dsn = string(val)
		}
	}

	// Try to find in config
	if dsn == "" && connRef != "" && d.deps.Config != nil {
		for _, conn := range d.deps.Config.Database.Connections {
			if conn.Name == connRef {
				driver = conn.Driver
				// Try legacy DSNRef first
				if conn.DSNRef != "" && d.deps.CredStore != nil {
					val, err := d.deps.CredStore.Get(conn.DSNRef, "data_trace")
					if err == nil {
						dsn = string(val)
					}
				}
				// Build DSN from individual fields if DSNRef wasn't available
				if dsn == "" && conn.Host != "" {
					pass := ""
					if conn.PassRef != "" && d.deps.CredStore != nil {
						val, err := d.deps.CredStore.Get(conn.PassRef, "data_trace")
						if err == nil {
							pass = string(val)
						}
					}
					dsn = dbdrivers.BuildDSN(conn.Driver, conn.Host, conn.Port, conn.Username, pass, conn.Database, conn.SSLMode, conn.FilePath, conn.CAFile, "")
				}
				// SQLite: use file path
				if dsn == "" && conn.FilePath != "" {
					dsn = conn.FilePath
				}
				break
			}
		}
	}

	if dsn == "" {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  "DataTrace requires database connection — provide 'dsn' parameter or configure connection_ref in Settings > Database",
			Data: map[string]interface{}{
				"supported_drivers": driverNames(),
				"hint":              "Go to Settings > Database to add a connection, or pass dsn + driver params directly",
			},
		}, nil
	}
	if driver == "" {
		driver = guessDriver(dsn)
	}

	d.emitProgress(ctx, 0.1, fmt.Sprintf("Connecting to %s database", driverDisplayName(driver)))

	db, err := sql.Open(driver, dsn)
	if err != nil {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("open database (%s): %v", driver, err),
			Data:   map[string]interface{}{"driver": driver},
		}, nil
	}
	defer db.Close()

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	if err := db.PingContext(ctx); err != nil {
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("database ping failed (%s): %v", driver, err),
			Data:   map[string]interface{}{"driver": driver, "action": action},
		}, nil
	}

	data := map[string]interface{}{
		"driver":       driver,
		"driver_name":  driverDisplayName(driver),
		"action":       action,
	}

	switch action {
	case "query":
		result, err := d.actionQuery(ctx, db, query, data)
		if err != nil {
			return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: data}, nil
		}
		data = result

	case "ping":
		data["connected"] = true
		data["message"] = fmt.Sprintf("%s database connection successful", driverDisplayName(driver))

	case "tables":
		result, err := d.actionTables(ctx, db, driver, data)
		if err != nil {
			return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: data}, nil
		}
		data = result

	case "schema", "describe":
		tableName, _ := job.Params["table"].(string)
		if tableName == "" {
			tableName, _ = job.Params["table_name"].(string)
		}
		result, err := d.actionSchema(ctx, db, driver, tableName, data)
		if err != nil {
			return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: data}, nil
		}
		data = result

	case "schema_validation":
		tableName, _ := job.Params["table"].(string)
		if tableName == "" {
			tableName, _ = job.Params["table_name"].(string)
		}
		expectedJSON, _ := job.Params["expected_columns"].(string)
		result, err := d.actionSchemaValidation(ctx, db, driver, tableName, expectedJSON, data)
		if err != nil {
			return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: data}, nil
		}
		data = result

	case "data_compare":
		query1, _ := job.Params["query1"].(string)
		query2, _ := job.Params["query2"].(string)
		if query1 == "" {
			query1 = query // fall back to "query" param
		}
		result, err := d.actionDataCompare(ctx, db, query1, query2, data)
		if err != nil {
			return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: data}, nil
		}
		data = result

	case "migration_check":
		result, err := d.actionMigrationCheck(ctx, db, driver, data)
		if err != nil {
			return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: data}, nil
		}
		data = result

	case "row_count":
		tableName, _ := job.Params["table"].(string)
		if tableName == "" {
			tableName, _ = job.Params["table_name"].(string)
		}
		result, err := d.actionRowCount(ctx, db, tableName, data)
		if err != nil {
			return &core.Result{Status: core.AgentStatusFailed, Error: err.Error(), Data: data}, nil
		}
		data = result

	default:
		return &core.Result{
			Status: core.AgentStatusFailed,
			Error:  fmt.Sprintf("unknown action: %s", action),
			Data: map[string]interface{}{
				"supported_actions": []string{"query", "ping", "tables", "schema", "describe", "schema_validation", "data_compare", "migration_check", "row_count"},
			},
		}, nil
	}

	d.emitProgress(ctx, 1.0, "Database operation complete")
	data["next_agent"] = "TaskMaster"

	// AI analysis for query results
	if d.deps.LLM != nil && d.deps.LLM.Available() && (action == "query" || action == "data_compare" || action == "schema_validation") {
		d.emitProgress(ctx, 0.9, "AI analyzing results")
		jsonData, _ := json.Marshal(data)
		if len(jsonData) > 3000 {
			jsonData = jsonData[:3000]
		}
		llmResp, err := d.deps.LLM.Complete(ctx,
			"You are a database expert. Analyze this result and note any data anomalies, concerns, or issues in 2-3 sentences.",
			fmt.Sprintf("Action: %s\nDriver: %s\nData:\n%s", action, driver, string(jsonData)),
		)
		if err == nil {
			data["ai_analysis"] = llmResp.Content
		}
	}

	return &core.Result{
		ID:     uuid.New().String(),
		Status: core.AgentStatusSuccess,
		Data:   data,
	}, nil
}

// --- Actions ---

func (d *DataTrace) actionQuery(ctx context.Context, db *sql.DB, query string, data map[string]interface{}) (map[string]interface{}, error) {
	if query == "" {
		return nil, fmt.Errorf("'query' action requires 'query' parameter")
	}
	if !isReadOnly(query) {
		return nil, fmt.Errorf("only read-only queries allowed (SELECT, SHOW, DESCRIBE, EXPLAIN, WITH)")
	}

	d.emitProgress(ctx, 0.3, fmt.Sprintf("Executing: %s", truncateQuery(query)))

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}
	defer rows.Close()

	results, columns := scanRows(rows, 500)
	data["columns"] = columns
	data["rows"] = results
	data["row_count"] = len(results)
	data["query"] = query
	return data, nil
}

func (d *DataTrace) actionTables(ctx context.Context, db *sql.DB, driver string, data map[string]interface{}) (map[string]interface{}, error) {
	d.emitProgress(ctx, 0.3, "Listing tables")

	tableQuery := "SELECT name FROM sqlite_master WHERE type='table' ORDER BY name"
	if info, ok := dbdrivers.SupportedDrivers[driver]; ok {
		tableQuery = info.ListTables
	}

	rows, err := db.QueryContext(ctx, tableQuery)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err == nil {
			tables = append(tables, t)
		}
	}
	data["tables"] = tables
	data["table_count"] = len(tables)
	return data, nil
}

func (d *DataTrace) actionSchema(ctx context.Context, db *sql.DB, driver, tableName string, data map[string]interface{}) (map[string]interface{}, error) {
	if tableName == "" {
		return nil, fmt.Errorf("'schema' action requires 'table' parameter")
	}

	d.emitProgress(ctx, 0.3, fmt.Sprintf("Describing table: %s", tableName))

	var schemaQuery string
	var useParam bool

	if info, ok := dbdrivers.SupportedDrivers[driver]; ok {
		if info.SchemaPlaceholder == "$1" || info.SchemaPlaceholder == ":1" {
			schemaQuery = info.ListSchema
			useParam = true
		} else {
			schemaQuery = fmt.Sprintf(info.ListSchema, tableName)
		}
	} else {
		schemaQuery = fmt.Sprintf("DESCRIBE %s", tableName)
	}

	var rows *sql.Rows
	var err error
	if useParam {
		rows, err = db.QueryContext(ctx, schemaQuery, tableName)
	} else {
		rows, err = db.QueryContext(ctx, schemaQuery)
	}
	if err != nil {
		return nil, fmt.Errorf("describe table %q: %w", tableName, err)
	}
	defer rows.Close()

	results, columns := scanRows(rows, 1000)
	data["table"] = tableName
	data["columns"] = columns
	data["schema"] = results
	data["column_count"] = len(results)
	return data, nil
}

func (d *DataTrace) actionSchemaValidation(ctx context.Context, db *sql.DB, driver, tableName, expectedJSON string, data map[string]interface{}) (map[string]interface{}, error) {
	if tableName == "" {
		return nil, fmt.Errorf("'schema_validation' requires 'table' parameter")
	}

	d.emitProgress(ctx, 0.3, fmt.Sprintf("Validating schema for: %s", tableName))

	// Get actual schema
	schemaData, err := d.actionSchema(ctx, db, driver, tableName, map[string]interface{}{})
	if err != nil {
		return nil, err
	}

	actualCols := schemaData["schema"].([]map[string]interface{})
	data["table"] = tableName
	data["actual_columns"] = actualCols
	data["actual_column_count"] = len(actualCols)

	// If expected columns provided, compare
	if expectedJSON != "" {
		var expected []map[string]string
		if err := json.Unmarshal([]byte(expectedJSON), &expected); err != nil {
			return nil, fmt.Errorf("invalid expected_columns JSON: %w", err)
		}

		// Build actual column names set
		actualNames := map[string]bool{}
		for _, col := range actualCols {
			for _, v := range col {
				if name, ok := v.(string); ok {
					actualNames[strings.ToLower(name)] = true
					break // first column is typically the name
				}
			}
		}

		var missing, found []string
		for _, exp := range expected {
			name := exp["name"]
			if name == "" {
				name = exp["column_name"]
			}
			if actualNames[strings.ToLower(name)] {
				found = append(found, name)
			} else {
				missing = append(missing, name)
			}
		}

		data["expected_columns"] = expected
		data["found_columns"] = found
		data["missing_columns"] = missing
		data["validation_passed"] = len(missing) == 0
	} else {
		data["validation_passed"] = true
		data["note"] = "No expected_columns provided — showing actual schema only"
	}

	return data, nil
}

func (d *DataTrace) actionDataCompare(ctx context.Context, db *sql.DB, query1, query2 string, data map[string]interface{}) (map[string]interface{}, error) {
	if query1 == "" || query2 == "" {
		return nil, fmt.Errorf("'data_compare' requires 'query1' and 'query2' parameters (both must be read-only)")
	}
	if !isReadOnly(query1) || !isReadOnly(query2) {
		return nil, fmt.Errorf("only read-only queries allowed")
	}

	// Run both queries in parallel for faster comparisons
	d.emitProgress(ctx, 0.2, "Running queries in parallel")
	var results1, results2 []map[string]interface{}
	var cols1, cols2 []string
	var err1, err2 error

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		rows, e := db.QueryContext(ctx, query1)
		if e != nil {
			err1 = fmt.Errorf("query1 failed: %w", e)
			return
		}
		results1, cols1 = scanRows(rows, 500)
		rows.Close()
	}()
	go func() {
		defer wg.Done()
		rows, e := db.QueryContext(ctx, query2)
		if e != nil {
			err2 = fmt.Errorf("query2 failed: %w", e)
			return
		}
		results2, cols2 = scanRows(rows, 500)
		rows.Close()
	}()
	wg.Wait()

	if err1 != nil {
		return nil, err1
	}
	if err2 != nil {
		return nil, err2
	}

	d.emitProgress(ctx, 0.5, "Comparing results")

	// Compare
	data["query1"] = query1
	data["query2"] = query2
	data["result1_count"] = len(results1)
	data["result2_count"] = len(results2)
	data["result1_columns"] = cols1
	data["result2_columns"] = cols2
	data["row_count_match"] = len(results1) == len(results2)

	// Column comparison
	colsMatch := len(cols1) == len(cols2)
	if colsMatch {
		for i := range cols1 {
			if cols1[i] != cols2[i] {
				colsMatch = false
				break
			}
		}
	}
	data["columns_match"] = colsMatch

	// Row-level diff (simple: compare serialized rows)
	diffs := []map[string]interface{}{}
	maxCheck := len(results1)
	if len(results2) > maxCheck {
		maxCheck = len(results2)
	}
	if maxCheck > 100 {
		maxCheck = 100 // cap diff check
	}
	for i := 0; i < maxCheck; i++ {
		var r1, r2 map[string]interface{}
		if i < len(results1) {
			r1 = results1[i]
		}
		if i < len(results2) {
			r2 = results2[i]
		}
		j1, _ := json.Marshal(r1)
		j2, _ := json.Marshal(r2)
		if string(j1) != string(j2) {
			diffs = append(diffs, map[string]interface{}{
				"row":    i,
				"query1": r1,
				"query2": r2,
			})
		}
	}
	data["differences"] = diffs
	data["diff_count"] = len(diffs)
	data["data_matches"] = len(diffs) == 0 && len(results1) == len(results2)

	return data, nil
}

func (d *DataTrace) actionMigrationCheck(ctx context.Context, db *sql.DB, driver string, data map[string]interface{}) (map[string]interface{}, error) {
	d.emitProgress(ctx, 0.2, "Checking migration status")

	// Look for common migration tracking tables
	migrationTables := []string{
		"schema_migrations",       // Rails, Golang-migrate
		"flyway_schema_history",   // Flyway
		"_prisma_migrations",      // Prisma
		"alembic_version",         // Alembic (Python)
		"django_migrations",       // Django
		"knex_migrations",         // Knex.js
		"liquibase.databasechangelog", // Liquibase
		"goose_db_version",        // Goose
		"migrations",              // Generic
	}

	// First get all tables
	tablesData, err := d.actionTables(ctx, db, driver, map[string]interface{}{})
	if err != nil {
		return nil, fmt.Errorf("listing tables for migration check: %w", err)
	}
	allTables, _ := tablesData["tables"].([]string)
	tablesLower := make(map[string]string)
	for _, t := range allTables {
		tablesLower[strings.ToLower(t)] = t
	}

	data["total_tables"] = len(allTables)
	data["tables"] = allTables

	// Check each migration table
	foundMigrations := []map[string]interface{}{}
	for _, mt := range migrationTables {
		actualName, exists := tablesLower[strings.ToLower(mt)]
		if !exists {
			continue
		}

		// Try to read the latest entries
		q := fmt.Sprintf("SELECT * FROM %s ORDER BY 1 DESC", actualName)
		rows, err := db.QueryContext(ctx, q)
		if err != nil {
			foundMigrations = append(foundMigrations, map[string]interface{}{
				"table": actualName, "error": err.Error(),
			})
			continue
		}
		results, cols := scanRows(rows, 20)
		rows.Close()

		foundMigrations = append(foundMigrations, map[string]interface{}{
			"table":      actualName,
			"columns":    cols,
			"latest":     results,
			"entry_count": len(results),
		})
	}

	data["migration_tables_found"] = foundMigrations
	data["has_migration_tracking"] = len(foundMigrations) > 0

	if len(foundMigrations) == 0 {
		data["note"] = "No standard migration tracking tables found. Tables present: " + strings.Join(allTables, ", ")
	}

	return data, nil
}

func (d *DataTrace) actionRowCount(ctx context.Context, db *sql.DB, tableName string, data map[string]interface{}) (map[string]interface{}, error) {
	if tableName == "" {
		return nil, fmt.Errorf("'row_count' action requires 'table' parameter")
	}

	d.emitProgress(ctx, 0.3, fmt.Sprintf("Counting rows in: %s", tableName))

	var count int64
	// Use simple identifier — no user input in SQL beyond the validated table name
	q := fmt.Sprintf("SELECT COUNT(*) FROM %s", sanitizeIdentifier(tableName))
	if err := db.QueryRowContext(ctx, q).Scan(&count); err != nil {
		return nil, fmt.Errorf("row count for %q: %w", tableName, err)
	}

	data["table"] = tableName
	data["row_count"] = count
	return data, nil
}

// --- Helpers ---

func scanRows(rows *sql.Rows, maxRows int) ([]map[string]interface{}, []string) {
	columns, _ := rows.Columns()
	var results []map[string]interface{}
	for rows.Next() && len(results) < maxRows {
		cols := make([]interface{}, len(columns))
		colPtrs := make([]interface{}, len(columns))
		for i := range cols {
			colPtrs[i] = &cols[i]
		}
		if err := rows.Scan(colPtrs...); err != nil {
			continue
		}
		row := make(map[string]interface{})
		for i, colName := range columns {
			val := cols[i]
			if b, ok := val.([]byte); ok {
				row[colName] = string(b)
			} else {
				row[colName] = val
			}
		}
		results = append(results, row)
	}
	return results, columns
}

func isReadOnly(q string) bool {
	upper := strings.TrimSpace(strings.ToUpper(q))
	return strings.HasPrefix(upper, "SELECT") ||
		strings.HasPrefix(upper, "SHOW") ||
		strings.HasPrefix(upper, "DESCRIBE") ||
		strings.HasPrefix(upper, "EXPLAIN") ||
		strings.HasPrefix(upper, "WITH") || // CTEs
		strings.HasPrefix(upper, "PRAGMA") // SQLite
}

func guessDriver(dsn string) string {
	lower := strings.ToLower(dsn)
	switch {
	case strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") ||
		strings.Contains(lower, "sslmode=") || strings.Contains(lower, "5432"):
		return "postgres"
	case strings.HasPrefix(lower, "oracle://") || strings.Contains(lower, "1521"):
		return "oracle"
	case strings.HasPrefix(lower, "sqlserver://") || strings.HasPrefix(lower, "server=") ||
		strings.Contains(lower, "1433"):
		return "sqlserver"
	case strings.Contains(lower, "@tcp(") || strings.Contains(lower, "3306") ||
		strings.Contains(lower, "mysql"):
		return "mysql"
	case strings.HasSuffix(lower, ".db") || strings.HasSuffix(lower, ".sqlite") ||
		strings.HasSuffix(lower, ".sqlite3"):
		return "sqlite3"
	default:
		return "postgres" // default to most common
	}
}

func driverDisplayName(driver string) string {
	if info, ok := dbdrivers.SupportedDrivers[driver]; ok {
		return info.Name
	}
	return driver
}

func driverNames() []string {
	names := make([]string, 0, len(dbdrivers.SupportedDrivers))
	for k, v := range dbdrivers.SupportedDrivers {
		names = append(names, fmt.Sprintf("%s (%s)", k, v.Name))
	}
	return names
}

func sanitizeIdentifier(name string) string {
	// Only allow alphanumeric, underscore, dot, and hyphen
	var b strings.Builder
	for _, c := range name {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '.' || c == '-' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func truncateQuery(q string) string {
	if len(q) > 80 {
		return q[:80] + "..."
	}
	return q
}
