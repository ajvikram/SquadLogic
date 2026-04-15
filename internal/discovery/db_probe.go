package discovery

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"

	"github.com/squadlogic/squadlogic/internal/config"
	"github.com/squadlogic/squadlogic/internal/dbdrivers"
	_ "github.com/squadlogic/squadlogic/internal/dbdrivers" // register drivers
)

// dbValToString converts a database/sql scanned value to a string.
// This is necessary because some drivers (notably MySQL) return []byte
// for string columns, and fmt.Sprintf("%v", []byte{...}) prints the
// numeric byte values instead of the actual string.
func dbValToString(v interface{}) string {
	switch val := v.(type) {
	case []byte:
		return string(val)
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", val)
	}
}

// DiscoverDatabase performs lightweight schema discovery for a single DB connection.
// It lists tables and for each table fetches column metadata.
// Uses read-only queries against information_schema/catalog views — no data is read.
func DiscoverDatabase(ctx context.Context, conn config.DBConnection, dsn string) (*DBConnectionMeta, error) {
	info, ok := dbdrivers.SupportedDrivers[conn.Driver]
	if !ok {
		return nil, fmt.Errorf("unsupported driver: %s", conn.Driver)
	}

	db, err := sql.Open(info.DriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	defer db.Close()

	// Limit impact: one connection, short timeout
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}

	meta := &DBConnectionMeta{
		Name:   conn.Name,
		Driver: conn.Driver,
	}

	// Discover tables
	tableNames, err := listTables(ctx, db, info)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}

	// Discover columns for each table (lightweight — information_schema only)
	for _, tn := range tableNames {
		cols, err := listColumns(ctx, db, info, tn)
		if err != nil {
			// Skip tables we can't introspect rather than aborting
			cols = []ColumnMeta{{Name: "(error)", DataType: err.Error()}}
		}
		meta.Tables = append(meta.Tables, TableMeta{
			Name:    tn,
			Columns: cols,
		})
	}

	return meta, nil
}

func listTables(ctx context.Context, db *sql.DB, info dbdrivers.DriverInfo) ([]string, error) {
	rows, err := db.QueryContext(ctx, info.ListTables)
	if err != nil {
		return nil, err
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

func listColumns(ctx context.Context, db *sql.DB, info dbdrivers.DriverInfo, table string) ([]ColumnMeta, error) {
	var rows *sql.Rows
	var err error

	switch {
	case info.SchemaPlaceholder == "$1" || info.SchemaPlaceholder == ":1":
		// Parameterized query (Postgres, Oracle)
		rows, err = db.QueryContext(ctx, info.ListSchema, table)
	case info.SchemaPlaceholder == "%s":
		// Inline substitution (MySQL DESCRIBE, SQLite PRAGMA)
		q := strings.Replace(info.ListSchema, "%s", table, 1)
		rows, err = db.QueryContext(ctx, q)
	default:
		return nil, fmt.Errorf("unknown placeholder format: %s", info.SchemaPlaceholder)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	colNames, _ := rows.Columns()
	var cols []ColumnMeta

	for rows.Next() {
		// Dynamic scan — schemas vary per driver
		vals := make([]interface{}, len(colNames))
		ptrs := make([]interface{}, len(colNames))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			continue
		}

		col := ColumnMeta{}
		for i, cn := range colNames {
			s := dbValToString(vals[i])
			switch strings.ToLower(cn) {
			case "column_name", "name", "field":
				col.Name = s
			case "data_type", "type":
				col.DataType = s
			case "is_nullable", "nullable", "null", "notnull":
				col.Nullable = s
			case "column_default", "default", "dflt_value":
				col.DefaultVal = s
			case "pk":
				col.IsPK = s == "1"
			}
		}
		cols = append(cols, col)
	}
	return cols, rows.Err()
}

// DiscoverDatabaseSchemas discovers schema names and table counts for a connection.
// This is Step 1 of lazy discovery — fast, no column introspection.
func DiscoverDatabaseSchemas(ctx context.Context, conn config.DBConnection, dsn string) (*DBConnectionMeta, error) {
	info, ok := dbdrivers.SupportedDrivers[conn.Driver]
	if !ok {
		return nil, fmt.Errorf("unsupported driver: %s", conn.Driver)
	}

	// SQLite has no schemas — fall back to full discovery
	if info.ListSchemas == "" {
		return DiscoverDatabase(ctx, conn, dsn)
	}

	db, err := sql.Open(info.DriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}
	fmt.Fprintf(os.Stderr, "[discovery] schema probe: connected to %s (%s)\n", conn.Name, conn.Driver)

	meta := &DBConnectionMeta{Name: conn.Name, Driver: conn.Driver}

	// Batch: get schema names + table counts in one query to avoid N+1
	var batchQ string
	switch conn.Driver {
	case "postgres":
		batchQ = `SELECT s.schema_name, COUNT(t.table_name)
			FROM information_schema.schemata s
			LEFT JOIN information_schema.tables t ON t.table_schema = s.schema_name
			WHERE s.schema_name NOT IN ('pg_catalog','information_schema','pg_toast')
			GROUP BY s.schema_name ORDER BY s.schema_name`
	case "mysql":
		batchQ = `SELECT s.schema_name, COUNT(t.table_name)
			FROM information_schema.schemata s
			LEFT JOIN information_schema.tables t ON t.table_schema = s.schema_name
			WHERE s.schema_name NOT IN ('information_schema','performance_schema','mysql','sys')
			GROUP BY s.schema_name ORDER BY s.schema_name`
	case "oracle":
		batchQ = `SELECT u.username, COUNT(t.table_name)
			FROM all_users u
			LEFT JOIN all_tables t ON t.owner = u.username
			WHERE u.username NOT IN (
			  'SYS','SYSTEM','DBSNMP','OUTLN','DIP','ORACLE_OCM',
			  'APPQOSSYS','WMSYS','XDB','ANONYMOUS','XS$NULL',
			  'CTXSYS','MDSYS','OLAPSYS','ORDDATA','ORDPLUGINS',
			  'ORDSYS','SI_INFORMTN_SCHEMA','GSMADMIN_INTERNAL',
			  'AUDSYS','DBSFWUSER','DGPDB_INT','DVF','DVSYS',
			  'GGSYS','GSMCATUSER','GSMUSER','LBACSYS','MDDATA',
			  'OJVMSYS','REMOTE_SCHEDULER_AGENT','SYS$UMF',
			  'SYSBACKUP','SYSDG','SYSKM','SYSRAC'
			)
			GROUP BY u.username ORDER BY u.username`
	}

	// Try batch query first, fall back to N+1 for other drivers
	var usedBatch bool
	if batchQ != "" {
		fmt.Fprintf(os.Stderr, "[discovery] schema probe: running batch query for %s\n", conn.Name)
		rows, err := db.QueryContext(ctx, batchQ)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var name string
				var count int
				if err := rows.Scan(&name, &count); err != nil {
					continue
				}
				meta.Schemas = append(meta.Schemas, SchemaMeta{Name: name, TableCount: count})
			}
			if rows.Err() == nil {
				usedBatch = true
				fmt.Fprintf(os.Stderr, "[discovery] schema probe: batch found %d schemas for %s\n", len(meta.Schemas), conn.Name)
			}
		} else {
			fmt.Fprintf(os.Stderr, "[discovery] schema probe: batch query failed for %s: %v, falling back to N+1\n", conn.Name, err)
		}
	}

	if !usedBatch {
		rows, err := db.QueryContext(ctx, info.ListSchemas)
		if err != nil {
			return nil, fmt.Errorf("list schemas: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				continue
			}
			sm := SchemaMeta{Name: name}
			if info.CountTablesIn != "" {
				var count int
				row := db.QueryRowContext(ctx, info.CountTablesIn, name)
				if row.Scan(&count) == nil {
					sm.TableCount = count
				}
			}
			meta.Schemas = append(meta.Schemas, sm)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	return meta, nil
}

// DiscoverDatabaseTables discovers tables and columns for a specific schema in a connection.
// This is Step 2 of lazy discovery — triggered when user expands a schema node.
func DiscoverDatabaseTables(ctx context.Context, conn config.DBConnection, dsn, schemaName string) ([]TableMeta, error) {
	info, ok := dbdrivers.SupportedDrivers[conn.Driver]
	if !ok {
		return nil, fmt.Errorf("unsupported driver: %s", conn.Driver)
	}

	db, err := sql.Open(info.DriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}

	// List tables in the specific schema
	var tableNames []string
	if info.ListTablesIn != "" {
		rows, err := db.QueryContext(ctx, info.ListTablesIn, schemaName)
		if err != nil {
			return nil, fmt.Errorf("list tables in %s: %w", schemaName, err)
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				continue
			}
			tableNames = append(tableNames, name)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		// Fallback for drivers without ListTablesIn
		tableNames, err = listTables(ctx, db, info)
		if err != nil {
			return nil, fmt.Errorf("list tables: %w", err)
		}
	}

	// Fetch columns for each table
	var tables []TableMeta
	for _, tn := range tableNames {
		cols, err := listColumnsInSchema(ctx, db, info, schemaName, tn)
		if err != nil {
			cols = []ColumnMeta{{Name: "(error)", DataType: err.Error()}}
		}
		tables = append(tables, TableMeta{
			Name:    tn,
			Schema:  schemaName,
			Columns: cols,
		})
	}

	return tables, nil
}

func listColumnsInSchema(ctx context.Context, db *sql.DB, info dbdrivers.DriverInfo, schema, table string) ([]ColumnMeta, error) {
	// Prefer schema-qualified query if available
	if info.ListSchemaIn == "" {
		return listColumns(ctx, db, info, table)
	}

	var rows *sql.Rows
	var err error

	switch {
	case info.SchemaPlaceholder == "$1" || info.SchemaPlaceholder == ":1":
		rows, err = db.QueryContext(ctx, info.ListSchemaIn, schema, table)
	case info.SchemaPlaceholder == "%s":
		// MySQL uses ? placeholders for ListSchemaIn
		rows, err = db.QueryContext(ctx, info.ListSchemaIn, schema, table)
	default:
		return listColumns(ctx, db, info, table)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	colNames, _ := rows.Columns()
	var cols []ColumnMeta

	for rows.Next() {
		vals := make([]interface{}, len(colNames))
		ptrs := make([]interface{}, len(colNames))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			continue
		}
		col := ColumnMeta{}
		for i, cn := range colNames {
			s := dbValToString(vals[i])
			switch strings.ToLower(cn) {
			case "column_name", "name", "field":
				col.Name = s
			case "data_type", "type":
				col.DataType = s
			case "is_nullable", "nullable", "null", "notnull":
				col.Nullable = s
			case "column_default", "default", "dflt_value":
				col.DefaultVal = s
			case "pk":
				col.IsPK = s == "1"
			}
		}
		cols = append(cols, col)
	}
	return cols, rows.Err()
}
