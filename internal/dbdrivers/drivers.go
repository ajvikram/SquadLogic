// Package dbdrivers registers database/sql drivers via blank imports.
// Import this package from any file that needs database connectivity.
package dbdrivers

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"hash/fnv"
	"net/url"
	"os"
	"sync"

	// PostgreSQL driver
	_ "github.com/lib/pq"

	// MySQL driver
	"github.com/go-sql-driver/mysql"

	// Oracle driver
	_ "github.com/sijms/go-ora/v2"
)

var (
	mysqlTLSMu    sync.Mutex
	mysqlTLSNames = map[string]string{}
)

// SupportedDrivers lists the available driver names and their DSN format hints.
var SupportedDrivers = map[string]DriverInfo{
	"postgres": {
		Name:       "PostgreSQL",
		DriverName: "postgres",
		DSNFormat:  "postgres://user:password@host:5432/dbname?sslmode=disable",
		ListSchemas: `SELECT schema_name FROM information_schema.schemata
			WHERE schema_name NOT IN ('pg_catalog','information_schema','pg_toast')
			ORDER BY schema_name`,
		ListTables:   "SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' ORDER BY table_name",
		ListTablesIn: "SELECT table_name FROM information_schema.tables WHERE table_schema = $1 ORDER BY table_name",
		ListSchema: `SELECT column_name, data_type, is_nullable, column_default
FROM information_schema.columns WHERE table_name = $1 ORDER BY ordinal_position`,
		ListSchemaIn: `SELECT column_name, data_type, is_nullable, column_default
FROM information_schema.columns WHERE table_schema = $1 AND table_name = $2 ORDER BY ordinal_position`,
		SchemaPlaceholder: "$1",
		CountTablesIn:     "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = $1",
	},
	"mysql": {
		Name:         "MySQL",
		DriverName:   "mysql",
		DSNFormat:    "user:password@tcp(host:3306)/dbname?parseTime=true",
		ListSchemas:  "SELECT schema_name FROM information_schema.schemata WHERE schema_name NOT IN ('information_schema','performance_schema','mysql','sys') ORDER BY schema_name",
		ListTables:   "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() ORDER BY table_name",
		ListTablesIn: "SELECT table_name FROM information_schema.tables WHERE table_schema = ? ORDER BY table_name",
		ListSchema:   "DESCRIBE %s",
		ListSchemaIn: `SELECT column_name, data_type, is_nullable, column_default
FROM information_schema.columns WHERE table_schema = ? AND table_name = ? ORDER BY ordinal_position`,
		SchemaPlaceholder: "%s",
		CountTablesIn:     "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ?",
	},
	"oracle": {
		Name:              "Oracle",
		DriverName:        "oracle",
		DSNFormat:         "oracle://user:password@host:1521/service_name",
		ListSchemas:       "SELECT username AS schema_name FROM all_users ORDER BY username",
		ListTables:        "SELECT table_name FROM user_tables ORDER BY table_name",
		ListTablesIn:      "SELECT table_name FROM all_tables WHERE owner = UPPER(:1) ORDER BY table_name",
		ListSchema:        "SELECT column_name, data_type, nullable FROM user_tab_columns WHERE table_name = UPPER(:1) ORDER BY column_id",
		ListSchemaIn:      "SELECT column_name, data_type, nullable FROM all_tab_columns WHERE owner = UPPER(:1) AND table_name = UPPER(:2) ORDER BY column_id",
		SchemaPlaceholder: ":1",
		CountTablesIn:     "SELECT COUNT(*) FROM all_tables WHERE owner = UPPER(:1)",
	},
	"sqlite3": {
		Name:              "SQLite",
		DriverName:        "sqlite3",
		DSNFormat:         "/path/to/database.db",
		ListTables:        "SELECT name FROM sqlite_master WHERE type='table' ORDER BY name",
		ListSchema:        "PRAGMA table_info(%s)",
		SchemaPlaceholder: "%s",
	},
}

// DriverInfo describes a supported database driver.
type DriverInfo struct {
	Name              string // Human-readable name
	DriverName        string // database/sql driver name
	DSNFormat         string // Example DSN format
	ListSchemas       string // SQL to list schema names (empty = driver has no schemas)
	ListTables        string // SQL to list all tables (default schema)
	ListTablesIn      string // SQL to list tables in a specific schema (use SchemaPlaceholder)
	ListSchema        string // SQL to get columns for one table (use SchemaPlaceholder)
	ListSchemaIn      string // SQL to get columns for schema.table (needs 2 placeholders)
	SchemaPlaceholder string // Placeholder format for table name in ListSchema
	CountTablesIn     string // SQL to count tables in a schema (use SchemaPlaceholder)
}

// DefaultPort returns the default port for a driver.
func DefaultPort(driver string) int {
	switch driver {
	case "postgres":
		return 5432
	case "mysql":
		return 3306
	case "oracle":
		return 1521
	case "sqlserver":
		return 1433
	default:
		return 0
	}
}

// BuildDSN constructs a connection string from individual fields.
// If dsn is non-empty it is returned as-is (legacy mode).
func BuildDSN(driver, host string, port int, user, pass, dbname, sslMode, filePath, caFile, legacyDSN string) string {
	if legacyDSN != "" {
		return legacyDSN
	}
	if port == 0 {
		port = DefaultPort(driver)
	}
	switch driver {
	case "postgres":
		ssl := sslMode
		if ssl == "" {
			ssl = "disable"
		}
		pgDSN := fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=%s&connect_timeout=15&statement_timeout=60000",
			url.PathEscape(user), url.PathEscape(pass), host, port, url.PathEscape(dbname), ssl)
		if caFile != "" {
			pgDSN += "&sslrootcert=" + url.QueryEscape(caFile)
		}
		return pgDSN
	case "mysql":
		// Map generic ssl_mode values to go-sql-driver/mysql tls parameter.
		tlsParam := "false"
		switch sslMode {
		case "require":
			tlsParam = "true"
		case "verify-full", "verify-ca":
			tlsParam = "true"
		case "preferred", "prefer":
			tlsParam = "preferred"
		case "skip-verify":
			tlsParam = "skip-verify"
		case "disable", "":
			tlsParam = "false"
		default:
			tlsParam = sslMode
		}
		// If a CA file is provided, register a custom TLS config that includes it.
		// This overrides the simple tls param so the server cert is verified against the CA.
		if caFile != "" {
			name, err := registerMySQLTLSConfig(caFile, sslMode)
			if err != nil {
				fmt.Fprintf(os.Stderr, "[dbdrivers] WARNING: failed to register MySQL TLS config with CA %q: %v\n", caFile, err)
			} else {
				fmt.Fprintf(os.Stderr, "[dbdrivers] registered MySQL TLS config %q (sslMode=%s, caFile=%s)\n", name, sslMode, caFile)
				tlsParam = name
			}
		}
		return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true&tls=%s&timeout=15s&readTimeout=60s",
			user, pass, host, port, dbname, tlsParam)
	case "oracle":
		return fmt.Sprintf("oracle://%s:%s@%s:%d/%s",
			url.PathEscape(user), url.PathEscape(pass), host, port, dbname)
	case "sqlserver":
		return fmt.Sprintf("sqlserver://%s:%s@%s:%d?database=%s",
			url.PathEscape(user), url.PathEscape(pass), host, port, dbname)
	case "sqlite3":
		if filePath != "" {
			return filePath
		}
		return dbname
	default:
		return ""
	}
}

// registerMySQLTLSConfig registers a custom TLS config for go-sql-driver/mysql.
// sslMode controls hostname verification:
//   - "verify-full": full CA + hostname verification
//   - anything else ("verify-ca", "require", etc.): CA-only verification
//     (allows connecting by IP when cert lacks IP SANs)
func registerMySQLTLSConfig(caFile, sslMode string) (string, error) {
	mysqlTLSMu.Lock()
	defer mysqlTLSMu.Unlock()

	// Cache key includes sslMode since the TLS config varies
	cacheKey := caFile + "::" + sslMode
	if existing, ok := mysqlTLSNames[cacheKey]; ok {
		return existing, nil
	}

	caPem, err := os.ReadFile(caFile)
	if err != nil {
		return "", fmt.Errorf("read CA file %q: %w", caFile, err)
	}

	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPem) {
		return "", fmt.Errorf("invalid PEM CA certificate: %s", caFile)
	}

	// Also load system root CAs so the user-provided CA can complement them
	systemRoots, err := x509.SystemCertPool()
	if err != nil || systemRoots == nil {
		systemRoots = x509.NewCertPool()
	}
	systemRoots.AppendCertsFromPEM(caPem)

	h := fnv.New32a()
	_, _ = h.Write([]byte(cacheKey))
	name := fmt.Sprintf("custom_ca_%x", h.Sum32())

	tlsCfg := &tls.Config{
		RootCAs:    systemRoots,
		MinVersion: tls.VersionTLS12,
	}

	// For anything other than verify-full, skip hostname/IP verification
	// but still verify the certificate chain against the CA pool.
	// This handles the common case of connecting by IP address where the
	// server cert doesn't contain IP SANs.
	if sslMode != "verify-full" {
		// InsecureSkipVerify bypasses hostname validation only (connecting by IP
		// when the server cert lacks an IP SAN). Certificate chain validation
		// against the CA pool is still enforced by VerifyPeerCertificate below.
		tlsCfg.InsecureSkipVerify = true // #nosec G402 -- CA chain verified manually in VerifyPeerCertificate
		tlsCfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return fmt.Errorf("server sent no TLS certificates")
			}
			certs := make([]*x509.Certificate, len(rawCerts))
			for i, raw := range rawCerts {
				c, err := x509.ParseCertificate(raw)
				if err != nil {
					return fmt.Errorf("parse certificate: %w", err)
				}
				certs[i] = c
			}
			opts := x509.VerifyOptions{
				Roots:         systemRoots,
				Intermediates: x509.NewCertPool(),
			}
			for _, c := range certs[1:] {
				opts.Intermediates.AddCert(c)
			}
			_, err := certs[0].Verify(opts)
			if err != nil {
				// Include issuer info to help diagnose CA mismatch
				issuer := certs[0].Issuer.String()
				fmt.Fprintf(os.Stderr, "[dbdrivers] TLS verify failed: server cert issuer=%q, error=%v\n", issuer, err)
				return fmt.Errorf("%w (server cert issuer: %s — make sure your CA file matches this issuer)", err, issuer)
			}
			return nil
		}
	}

	if err := mysql.RegisterTLSConfig(name, tlsCfg); err != nil {
		return "", err
	}

	mysqlTLSNames[cacheKey] = name
	return name, nil
}
