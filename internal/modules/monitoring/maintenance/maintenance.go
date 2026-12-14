package maintenance

import (
	"context"
	"errors"
	"fmt"
	"github.com/cng1985/nwatch/internal/modules/admin/access"
	"github.com/cng1985/nwatch/internal/modules/jobs/cronjob"
	"github.com/cng1985/nwatch/internal/modules/monitoring/checker"
	"github.com/cng1985/nwatch/internal/modules/monitoring/shared"
	"github.com/cng1985/nwatch/internal/modules/notify/notifier"
	"github.com/cng1985/nwatch/internal/modules/ops/shell"
	"github.com/cng1985/nwatch/internal/platform/config"
	"github.com/cng1985/nwatch/internal/platform/settings"
	"go.uber.org/fx"
	"gorm.io/gorm"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Service struct {
	db       *gorm.DB
	cfg      *config.Config
	settings *settings.Store
	stop     chan struct{}
}

func New(db *gorm.DB, cfg *config.Config, store *settings.Store, lc fx.Lifecycle) *Service {
	s := &Service{db: db, cfg: cfg, settings: store, stop: make(chan struct{})}
	if lc != nil {
		lc.Append(fx.Hook{
			OnStart: func(context.Context) error {
				go s.loop()
				return nil
			},
			OnStop: func(context.Context) error {
				close(s.stop)
				return nil
			},
		})
	}
	return s
}

func (s *Service) loop() {
	s.RunOnce()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.RunOnce()
		case <-s.stop:
			return
		}
	}
}

func (s *Service) RunOnce() {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("数据维护异常", "panic", r)
		}
	}()
	snap := s.settings.Snapshot()
	now := time.Now()
	s.purge(&shared.MonitorCheck{}, "checked_at", now.AddDate(0, 0, -snap.CheckRetentionDays))
	s.purge(&shared.AlertEvent{}, "occurred_at", now.AddDate(0, 0, -snap.EventRetentionDays))
	s.purge(&notifier.NotificationLog{}, "sent_at", now.AddDate(0, 0, -snap.EventRetentionDays))
	s.purge(&shell.ShellCommand{}, "created_at", now.AddDate(0, 0, -30))
	s.purge(&access.LoginLog{}, "created_at", now.AddDate(0, 0, -180))
	runs := s.settings.RunRetention()
	cronjob.Prune(s.db, runs)
	checker.PruneScriptRuns(s.db, runs)
	if err := s.db.Where("bucket_type = ? AND bucket_time < ?", shared.BucketMinute, now.AddDate(0, 0, -snap.MetricRetentionDays)).
		Delete(&shared.MonitorMetric{}).Error; err != nil {
		slog.Error("清理分钟统计失败", "err", err.Error())
	}
	if err := s.db.Where("bucket_type = ? AND bucket_time < ?", shared.BucketHour, now.AddDate(0, 0, -snap.HourMetricRetentionDays)).
		Delete(&shared.MonitorMetric{}).Error; err != nil {
		slog.Error("清理小时统计失败", "err", err.Error())
	}
	if s.cfg.Backup.Enabled && BackupSupported(s.db) {
		s.maybeBackup(now)
	}
}

func (s *Service) purge(model any, column string, before time.Time) {
	if err := s.db.Where(column+" < ?", before).Delete(model).Error; err != nil {
		slog.Error("清理历史数据失败", "column", column, "err", err.Error())
	}
}

func (s *Service) maybeBackup(now time.Time) {
	loc := s.settings.Location()
	local := now.In(loc)
	if local.Hour() < s.cfg.Backup.Hour {
		return
	}
	name := fmt.Sprintf("nmonitor-%s.db", local.Format("20060102"))
	if err := os.MkdirAll(s.cfg.Backup.Dir, 0o755); err != nil {
		slog.Error("创建备份目录失败", "err", err.Error())
		return
	}
	dest := filepath.Join(s.cfg.Backup.Dir, name)
	if _, err := os.Stat(dest); err == nil {
		return
	}
	if err := BackupTo(s.db, dest); err != nil {
		slog.Error("自动备份失败", "err", err.Error())
		return
	}
	slog.Info("数据库已备份", "file", dest)
	s.pruneBackups()
}

func (s *Service) pruneBackups() {
	entries, err := os.ReadDir(s.cfg.Backup.Dir)
	if err != nil {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -s.cfg.Backup.RetentionDays)
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "nmonitor-") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(s.cfg.Backup.Dir, e.Name()))
		}
	}
}

// ErrBackupUnsupported 表示当前数据库不是 SQLite，不能用内置备份。
var ErrBackupUnsupported = errors.New("内置备份只支持 SQLite，MySQL 和 PostgreSQL 请使用 mysqldump、pg_dump 等数据库自带工具")

// BackupSupported 报告当前数据库能否用内置备份。
func BackupSupported(db *gorm.DB) bool {
	return db != nil && db.Dialector.Name() == "sqlite"
}

func BackupTo(db *gorm.DB, dest string) error {
	if !BackupSupported(db) {
		return ErrBackupUnsupported
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	safe := strings.ReplaceAll(dest, "'", "''")
	return db.Exec(fmt.Sprintf("VACUUM INTO '%s'", safe)).Error
}
