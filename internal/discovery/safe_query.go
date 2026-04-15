// Package discovery provides safe database querying and code exploration tools.
package discovery

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/squadlogic/squadlogic/internal/dbdrivers"
)

// QueryGuardrails defines the safety constraints for database queries.
type QueryGuardrails struct {
	MaxRows        int           // Hard limit on returned rows (default 200)
	Timeout        time.Duration // Query execution timeout (default 30s)
	RequireWhere   bool          // Require WHERE clause on non-aggregate queries
	BlockStarCount bool          // Block SELECT * on tables without WHERE
	MaxJoins       int           // Maximum number of JOIN clauses (default 5)
}

// DefaultGuardrails returns the default safety configuration.
func DefaultGuardrails() QueryGuardrails {
	return QueryGuardrails{
		MaxRows:        200,
		Timeout:        30 * time.Second,
		RequireWhere:   true,
		BlockStarCount: true,
		MaxJoins:       5,
	}
}

// QueryResult holds the query output plus metadata.
type QueryResult struct {
	Columns      []string                 `json:"columns"`
	Rows         []map[string]interface{} `json:"rows"`
	RowCount     int                      `json:"rowCount"`
	Truncated    bool                     `json:"truncated"`
	ExecutionMs  int64                    `json:"executionMs"`
	Warnings     []string                 `json:"warnings"`
	Query        string                   `json:"query"`
}

// ValidationError is returned when a query fails safety checks.
type ValidationError struct {
	Rule    string `json:"rule"`
	Message string `json:"message"`
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("[%s] %s", e.Rule, e.Message)
}

// ── Blocked patterns ────────────────────────────────────────────────────────

var (
	// dangerousKeywords that must never appear in a "read-only" query
	dangerousKeywords = []string{
		"INSERT", "UPDATE", "DELETE", "DROP", "ALTER", "TRUNCATE",
		"CREATE", "GRANT", "REVOKE", "EXEC", "EXECUTE",
		"MERGE", "REPLACE INTO", "CALL", "SET ",
	}

	// subqueryInFromRe matches correlated / nested sub-selects in FROM clause
	joinCountRe = regexp.MustCompile(`(?i)\bJOIN\b`)

	// Comment stripping patterns (prevent SQL comment obfuscation)
	lineCommentRe  = regexp.MustCompile(`--[^\n]*`)
	blockCommentRe = regexp.MustCompile(`/\*[\s\S]*?\*/`)
)

// ValidateQuery checks a SQL query against safeguards. Returns nil if safe.
func ValidateQuery(raw string, g QueryGuardrails) error {
	// Strip comments to prevent obfuscation attacks
	cleaned := lineCommentRe.ReplaceAllString(raw, " ")
	cleaned = blockCommentRe.ReplaceAllString(cleaned, " ")
	cleaned = strings.TrimSpace(cleaned)
	upper := strings.ToUpper(cleaned)

	// 1. Must start with SELECT or WITH (CTE)
	if !strings.HasPrefix(upper, "SELECT") && !strings.HasPrefix(upper, "WITH") {
		return &ValidationError{Rule: "read_only", Message: "Only SELECT and WITH (CTE) queries are allowed"}
	}

	// 2. Check for dangerous keywords
	for _, kw := range dangerousKeywords {
		// Use word boundary check to avoid false positives (e.g. "SELECTED")
		pattern := `\b` + kw + `\b`
		if kw == "SET " {
			pattern = `\bSET\s`
		}
		re := regexp.MustCompile(`(?i)` + pattern)
		if re.MatchString(upper) {
			return &ValidationError{
				Rule:    "dangerous_keyword",
				Message: fmt.Sprintf("Query contains forbidden keyword: %s", kw),
			}
		}
	}

	// 3. Block multiple statements (semicolons not at end)
	trimmed := strings.TrimRight(cleaned, "; \t\n\r")
	if strings.Contains(trimmed, ";") {
		return &ValidationError{Rule: "multi_statement", Message: "Multiple statements not allowed; only one query at a time"}
	}

	// 4. WHERE clause requirement (skip for aggregate-only queries and metadata queries)
	if g.RequireWhere && !isAggregate(upper) && !isMetadataQuery(upper) {
		if !strings.Contains(upper, "WHERE") && !strings.Contains(upper, "LIMIT") {
			return &ValidationError{
				Rule:    "require_filter",
				Message: "Query must include a WHERE or LIMIT clause to prevent full table scans. Add WHERE 1=1 LIMIT 100 if you want all rows.",
			}
		}
	}

	// 5. Block SELECT * without WHERE
	if g.BlockStarCount && strings.Contains(upper, "SELECT *") {
		if !strings.Contains(upper, "WHERE") && !strings.Contains(upper, "LIMIT") {
			return &ValidationError{
				Rule:    "no_star_without_filter",
				Message: "SELECT * requires a WHERE or LIMIT clause",
			}
		}
	}

	// 6. JOIN limit
	if g.MaxJoins > 0 {
		joinCount := len(joinCountRe.FindAllString(upper, -1))
		if joinCount > g.MaxJoins {
			return &ValidationError{
				Rule:    "max_joins",
				Message: fmt.Sprintf("Query has %d JOINs, maximum allowed is %d", joinCount, g.MaxJoins),
			}
		}
	}

	return nil
}

// isAggregate returns true if the query is an aggregate query (COUNT, SUM, AVG, etc.)
func isAggregate(upper string) bool {
	aggs := []string{"COUNT(", "SUM(", "AVG(", "MIN(", "MAX(", "COUNT ("}
	selectIdx := strings.Index(upper, "SELECT")
	fromIdx := strings.Index(upper, "FROM")
	if selectIdx < 0 || fromIdx < 0 {
		return false
	}
	selectClause := upper[selectIdx:fromIdx]
	for _, agg := range aggs {
		if strings.Contains(selectClause, agg) {
			return true
		}
	}
	return false
}

// isMetadataQuery detects queries against information_schema, pg_catalog, etc.
func isMetadataQuery(upper string) bool {
	metaSchemas := []string{
		"INFORMATION_SCHEMA", "PG_CATALOG", "PG_STAT",
		"SQLITE_MASTER", "ALL_TABLES", "USER_TABLES",
		"ALL_TAB_COLUMNS", "USER_TAB_COLUMNS",
		"ALL_USERS", "ALL_OBJECTS",
	}
	for _, s := range metaSchemas {
		if strings.Contains(upper, s) {
			return true
		}
	}
	return false
}

// injectLimit ensures the query has a row limit.
// If the query already has LIMIT, it's left alone. Otherwise LIMIT N is appended.
func injectLimit(query string, maxRows int, driver string) (string, bool) {
	upper := strings.ToUpper(query)
	trimmed := strings.TrimRight(query, "; \t\n\r")

	switch driver {
	case "oracle":
		// Oracle uses FETCH FIRST or ROWNUM
		if strings.Contains(upper, "FETCH FIRST") || strings.Contains(upper, "ROWNUM") {
			return query, false
		}
		return fmt.Sprintf("%s FETCH FIRST %d ROWS ONLY", trimmed, maxRows), true
	default:
		// Postgres, MySQL, SQLite use LIMIT
		if strings.Contains(upper, "LIMIT") {
			return query, false
		}
		return fmt.Sprintf("%s LIMIT %d", trimmed, maxRows), true
	}
}

// ExecuteSafeQuery validates and executes a query with guardrails.
func ExecuteSafeQuery(ctx context.Context, db *sql.DB, driverInfo dbdrivers.DriverInfo, query string, g QueryGuardrails) (*QueryResult, error) {
	// Validate
	if err := ValidateQuery(query, g); err != nil {
		return nil, err
	}

	result := &QueryResult{
		Query:    query,
		Warnings: []string{},
	}

	// Inject limit if not present
	finalQuery, limitAdded := injectLimit(query, g.MaxRows, driverInfo.DriverName)
	if limitAdded {
		result.Warnings = append(result.Warnings, fmt.Sprintf("Auto-added LIMIT %d to prevent large result sets", g.MaxRows))
	}

	// Execute with timeout
	queryCtx, cancel := context.WithTimeout(ctx, g.Timeout)
	defer cancel()

	start := time.Now()
	rows, err := db.QueryContext(queryCtx, finalQuery)
	if err != nil {
		return nil, fmt.Errorf("query execution: %w", err)
	}
	defer rows.Close()

	colNames, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("get columns: %w", err)
	}
	result.Columns = colNames

	maxRows := g.MaxRows
	if maxRows <= 0 {
		maxRows = 200
	}

	for rows.Next() {
		if len(result.Rows) >= maxRows {
			result.Truncated = true
			result.Warnings = append(result.Warnings, fmt.Sprintf("Result truncated at %d rows", maxRows))
			break
		}
		vals := make([]interface{}, len(colNames))
		ptrs := make([]interface{}, len(colNames))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			log.Printf("safe_query: scan error: %v", err)
			continue
		}
		row := make(map[string]interface{}, len(colNames))
		for i, col := range colNames {
			switch v := vals[i].(type) {
			case []byte:
				row[col] = string(v)
			case time.Time:
				row[col] = v.Format(time.RFC3339)
			default:
				row[col] = v
			}
		}
		result.Rows = append(result.Rows, row)
	}

	result.RowCount = len(result.Rows)
	result.ExecutionMs = time.Since(start).Milliseconds()

	if err := rows.Err(); err != nil {
		return result, fmt.Errorf("row iteration: %w", err)
	}

	return result, nil
}

// DescribeTable returns column metadata for a single table.
func DescribeTable(ctx context.Context, db *sql.DB, info dbdrivers.DriverInfo, tableName, schemaName string) ([]map[string]interface{}, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var rows *sql.Rows
	var err error

	switch {
	case schemaName != "" && info.ListSchemaIn != "":
		switch {
		case strings.Contains(info.ListSchemaIn, "$1"):
			rows, err = db.QueryContext(queryCtx, info.ListSchemaIn, schemaName, tableName)
		case strings.Contains(info.ListSchemaIn, ":1"):
			rows, err = db.QueryContext(queryCtx, info.ListSchemaIn, schemaName, tableName)
		case strings.Contains(info.ListSchemaIn, "?"):
			rows, err = db.QueryContext(queryCtx, info.ListSchemaIn, schemaName, tableName)
		default:
			q := strings.Replace(info.ListSchemaIn, info.SchemaPlaceholder, schemaName, 1)
			q = strings.Replace(q, info.SchemaPlaceholder, tableName, 1)
			rows, err = db.QueryContext(queryCtx, q)
		}
	case info.SchemaPlaceholder == "$1" || info.SchemaPlaceholder == ":1":
		rows, err = db.QueryContext(queryCtx, info.ListSchema, tableName)
	case info.SchemaPlaceholder == "%s":
		q := strings.Replace(info.ListSchema, "%s", tableName, 1)
		rows, err = db.QueryContext(queryCtx, q)
	default:
		rows, err = db.QueryContext(queryCtx, info.ListSchema, tableName)
	}

	if err != nil {
		return nil, fmt.Errorf("describe table %s: %w", tableName, err)
	}
	defer rows.Close()

	colNames, _ := rows.Columns()
	var result []map[string]interface{}

	for rows.Next() {
		vals := make([]interface{}, len(colNames))
		ptrs := make([]interface{}, len(colNames))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			continue
		}
		row := make(map[string]interface{}, len(colNames))
		for i, col := range colNames {
			switch v := vals[i].(type) {
			case []byte:
				row[col] = string(v)
			default:
				row[col] = v
			}
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

// ListTables returns all table names for a connection, optionally filtered by schema.
func ListTables(ctx context.Context, db *sql.DB, info dbdrivers.DriverInfo, schemaName string) ([]string, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var rows *sql.Rows
	var err error

	if schemaName != "" && info.ListTablesIn != "" {
		switch {
		case strings.Contains(info.ListTablesIn, "$1") || strings.Contains(info.ListTablesIn, ":1"):
			rows, err = db.QueryContext(queryCtx, info.ListTablesIn, schemaName)
		case strings.Contains(info.ListTablesIn, "?"):
			rows, err = db.QueryContext(queryCtx, info.ListTablesIn, schemaName)
		default:
			q := strings.Replace(info.ListTablesIn, info.SchemaPlaceholder, schemaName, 1)
			rows, err = db.QueryContext(queryCtx, q)
		}
	} else {
		rows, err = db.QueryContext(queryCtx, info.ListTables)
	}
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			continue
		}
		tables = append(tables, name)
	}
	return tables, rows.Err()
}

// ListSchemas returns available schema names for a connection.
func ListSchemas(ctx context.Context, db *sql.DB, info dbdrivers.DriverInfo) ([]string, error) {
	if info.ListSchemas == "" {
		return nil, nil // driver doesn't support schemas
	}

	queryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rows, err := db.QueryContext(queryCtx, info.ListSchemas)
	if err != nil {
		return nil, fmt.Errorf("list schemas: %w", err)
	}
	defer rows.Close()

	var schemas []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			continue
		}
		schemas = append(schemas, name)
	}
	return schemas, rows.Err()
}
