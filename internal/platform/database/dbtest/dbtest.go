// Package dbtest 让测试按环境变量选择数据库。
// 默认每个测试使用临时目录里的 SQLite 文件。设置 NWATCH_TEST_DB_DRIVER 和
// NWATCH_TEST_DB_DSN 后，每个测试在 MySQL 的独立数据库或 PostgreSQL 的独立 schema 里运行，
// 测试结束后删除，不会碰 DSN 里原有的表。
package dbtest

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cng1985/nwatch/internal/platform/config"
	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	EnvDriver = "NWATCH_TEST_DB_DRIVER"
	EnvDSN    = "NWATCH_TEST_DB_DSN"
)

// Driver 返回当前测试使用的数据库驱动：sqlite、mysql 或 postgres。
func Driver() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvDriver))) {
	case "mysql":
		return "mysql"
	case "postgres", "pgsql":
		return "postgres"
	default:
		return "sqlite"
	}
}

// Configure 把 cfg 的数据库指向本次测试专用的库。
func Configure(t testing.TB, cfg *config.Config) {
	t.Helper()
	switch Driver() {
	case "mysql":
		cfg.Database.Driver = "mysql"
		cfg.Database.DSN = mysqlDSN(t, requireDSN(t))
	case "postgres":
		cfg.Database.Driver = "postgres"
		cfg.Database.DSN = postgresDSN(t, requireDSN(t))
	default:
		cfg.Database.Driver = "sqlite"
		cfg.Database.Path = filepath.Join(t.TempDir(), "nwatch-test.db")
	}
}

func requireDSN(t testing.TB) string {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv(EnvDSN))
	if dsn == "" {
		t.Fatalf("设置了 %s 时必须同时设置 %s", EnvDriver, EnvDSN)
	}
	return dsn
}

func uniqueName(t testing.TB) string {
	t.Helper()
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	return "nwatch_t_" + hex.EncodeToString(raw)
}

func mysqlDSN(t testing.TB, base string) string {
	t.Helper()
	parsed, err := mysql.ParseDSN(base)
	if err != nil {
		t.Fatalf("解析 MySQL 连接串: %v", err)
	}
	name := uniqueName(t)
	exec(t, "mysql", base, "CREATE DATABASE `"+name+"` CHARACTER SET utf8mb4")
	t.Cleanup(func() { exec(t, "mysql", base, "DROP DATABASE IF EXISTS `"+name+"`") })
	parsed.DBName = name
	return parsed.FormatDSN()
}

func postgresDSN(t testing.TB, base string) string {
	t.Helper()
	name := uniqueName(t)
	exec(t, "pgx", base, `CREATE SCHEMA "`+name+`"`)
	t.Cleanup(func() { exec(t, "pgx", base, `DROP SCHEMA IF EXISTS "`+name+`" CASCADE`) })
	if strings.HasPrefix(base, "postgres://") || strings.HasPrefix(base, "postgresql://") {
		u, err := url.Parse(base)
		if err != nil {
			t.Fatalf("解析 PostgreSQL 连接串: %v", err)
		}
		q := u.Query()
		q.Set("search_path", name)
		u.RawQuery = q.Encode()
		return u.String()
	}
	return base + " search_path=" + name
}

func exec(t testing.TB, driver, dsn, statement string) {
	t.Helper()
	conn, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatalf("连接测试数据库: %v", err)
	}
	defer conn.Close()
	if _, err := conn.Exec(statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}
