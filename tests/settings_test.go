package tests

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/cng1985/nwatch/internal/platform/database/dbtest"
)

// 内置备份只适用于 SQLite；MySQL 和 PostgreSQL 返回明确的提示，而不是执行失败。
func TestBackupByDatabase(t *testing.T) {
	s := newTestServer(t)
	token := login(t, s)

	rec := do(t, s, http.MethodPost, "/api/backup", token, nil)
	if dbtest.Driver() != "sqlite" {
		assertCode(t, rec, 400)
		if !strings.Contains(rec.Body.String(), "只支持 SQLite") {
			t.Fatalf("backup %s", rec.Body.String())
		}
		rec = do(t, s, http.MethodGet, "/api/backup", token, nil)
		assertCode(t, rec, 400)
		return
	}
	assertCode(t, rec, 200)
	entries, err := os.ReadDir(s.cfg.Backup.Dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("backup files %v %v", entries, err)
	}
}
