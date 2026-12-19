// Package config 负责配置加载、覆盖与验证。
// 所有运行时 YAML 统一放在 configs/ 目录：application.yaml 是基础配置，
// application-dev.yaml / application-pro.yaml 是 profile 差异配置。
// 覆盖顺序：基础配置 < profile 配置 < 环境变量 < 命令行。
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Config 是进程配置的唯一来源。App 段是启动定位信息，由 app.Run 解析后传入。
type Config struct {
	App        AppConfig        `yaml:"app"`
	Server     ServerConfig     `yaml:"server"`
	Database   DatabaseConfig   `yaml:"database"`
	Scheduler  SchedulerConfig  `yaml:"scheduler"`
	Monitor    MonitorConfig    `yaml:"monitor"`
	History    HistoryConfig    `yaml:"history"`
	Security   SecurityConfig   `yaml:"security"`
	Logging    LoggingConfig    `yaml:"logging"`
	Backup     BackupConfig     `yaml:"backup"`
	Mail       MailConfig       `yaml:"mail"`
	Shell      ShellConfig      `yaml:"shell"`
	Service    ServiceConfig    `yaml:"service"`
	Docker     DockerConfig     `yaml:"docker"`
	Kubernetes KubernetesConfig `yaml:"kubernetes"`
	Files      FilesConfig      `yaml:"files"`
	Download   DownloadConfig   `yaml:"download"`
	Remote     RemoteConfig     `yaml:"remote"`
	Desktop    DesktopConfig    `yaml:"desktop"`
}

// AppConfig 记录启动定位参数。这些值先于 YAML 确定，YAML 中仅作展示且必须一致。
type AppConfig struct {
	Name      string `yaml:"name"`
	Profile   string `yaml:"profile"`
	BaseDir   string `yaml:"base_dir"`
	ConfigDir string `yaml:"config_dir"`
	DataDir   string `yaml:"data_dir"`
}

type ServerConfig struct {
	Host              string        `yaml:"host"`
	Port              int           `yaml:"port"`
	ReadHeaderTimeout time.Duration `yaml:"read_header_timeout"`
	IdleTimeout       time.Duration `yaml:"idle_timeout"`
	MaxHeaderBytes    int           `yaml:"max_header_bytes"`
	ShutdownTimeout   time.Duration `yaml:"shutdown_timeout"`
	TrustedProxies    []string      `yaml:"trusted_proxies"`
}

type DatabaseConfig struct {
	Enabled         bool          `yaml:"enabled"`
	Driver          string        `yaml:"driver"`
	DSN             string        `yaml:"dsn"`
	Path            string        `yaml:"path"`
	MaxOpenConns    int           `yaml:"max_open_conns"`
	MaxIdleConns    int           `yaml:"max_idle_conns"`
	ConnMaxLifetime time.Duration `yaml:"conn_max_lifetime"`
	BatchSize       int           `yaml:"batch_size"`
	SQLite          SQLiteConfig  `yaml:"sqlite"`
}

// Label 是日志和页面上显示的数据库：SQLite 显示文件路径，其他数据库只显示类型，不带连接串。
func (d DatabaseConfig) Label() string {
	switch d.Driver {
	case "", "sqlite":
		return d.Path
	case "mysql":
		return "MySQL"
	case "postgres", "pgsql":
		return "PostgreSQL"
	case "sqlserver":
		return "SQL Server"
	default:
		return d.Driver
	}
}

// SQLiteConfig 逐连接落实外键、忙等待与日志模式。
type SQLiteConfig struct {
	ForeignKeys bool          `yaml:"foreign_keys"`
	BusyTimeout time.Duration `yaml:"busy_timeout"`
	JournalMode string        `yaml:"journal_mode"`
}

type SchedulerConfig struct {
	WorkerCount  int           `yaml:"worker_count"`
	ScanInterval time.Duration `yaml:"scan_interval"`
	QueueSize    int           `yaml:"queue_size"`
}

type MonitorConfig struct {
	DefaultTimeout  time.Duration `yaml:"default_timeout"`
	DefaultInterval time.Duration `yaml:"default_interval"`
}

type HistoryConfig struct {
	CheckRetentionDays      int `yaml:"check_retention_days"`
	EventRetentionDays      int `yaml:"event_retention_days"`
	MetricRetentionDays     int `yaml:"metric_retention_days"`
	HourMetricRetentionDays int `yaml:"hour_metric_retention_days"`
	// RunRetentionDays 是定时任务和脚本执行记录的最长保留天数。
	RunRetentionDays int `yaml:"run_retention_days"`
	// RunExpireAction 是执行记录超期后的处理方式：delete 删除，archive 移入存档表。
	RunExpireAction string `yaml:"run_expire_action"`
}

const (
	RunExpireDelete  = "delete"
	RunExpireArchive = "archive"

	DefaultRunRetentionDays = 5
)

// ValidRunExpireAction 报告 action 是否是支持的超期处理方式。
func ValidRunExpireAction(action string) bool {
	return action == RunExpireDelete || action == RunExpireArchive
}

type SecurityConfig struct {
	Username  string        `yaml:"username"`
	Password  string        `yaml:"password"`
	JWTSecret string        `yaml:"jwt_secret"`
	JWTTTL    time.Duration `yaml:"jwt_ttl"`
}

type LoggingConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

type BackupConfig struct {
	Enabled       bool   `yaml:"enabled"`
	Dir           string `yaml:"dir"`
	RetentionDays int    `yaml:"retention_days"`
	Hour          int    `yaml:"hour"`
}

type MailConfig struct {
	Enabled    bool   `yaml:"enabled"`
	Host       string `yaml:"host"`
	Port       int    `yaml:"port"`
	Username   string `yaml:"username"`
	Password   string `yaml:"password"`
	From       string `yaml:"from"`
	To         string `yaml:"to"`
	Encryption string `yaml:"encryption"`
}

// ServiceConfig 控制管理台里的 systemd 服务管理。
type ServiceConfig struct {
	Enabled bool `yaml:"enabled"`
}

// DockerConfig 控制管理台里的本机 Docker 管理。
type DockerConfig struct {
	Enabled bool `yaml:"enabled"`
}

// KubernetesConfig 控制管理台里的 kubectl 管理。Context 和 Kubeconfig 为空时使用本机默认配置。
type KubernetesConfig struct {
	Enabled    bool   `yaml:"enabled"`
	Context    string `yaml:"context"`
	Kubeconfig string `yaml:"kubeconfig"`
}

// DownloadConfig 控制离线下载。Dir 为空时使用数据目录下的 downloads。
type DownloadConfig struct {
	Enabled       bool   `yaml:"enabled"`
	Dir           string `yaml:"dir"`
	MaxConcurrent int    `yaml:"max_concurrent"`
	MaxFileMB     int    `yaml:"max_file_mb"`
	Torrent       bool   `yaml:"torrent"`
}

// FilesConfig 控制管理台里的电脑文件夹。Roots 为空时可以访问进程能读写的全部目录。
type FilesConfig struct {
	Enabled     bool     `yaml:"enabled"`
	MaxUploadMB int      `yaml:"max_upload_mb"`
	Roots       []string `yaml:"roots"`
}

// RemoteConfig 控制管理台里的远程 SSH 终端。密码和私钥用登录密钥加密后保存。
type RemoteConfig struct {
	Enabled     bool          `yaml:"enabled"`
	IdleTimeout time.Duration `yaml:"idle_timeout"`
	MaxLifetime time.Duration `yaml:"max_lifetime"`
	MaxSessions int           `yaml:"max_sessions"`
}

// DesktopConfig 控制管理台里的 Windows 远程桌面。密码用登录密钥加密后保存。
// Clipboard 是文字剪贴板，FileTransfer 是通过剪贴板上传和下载文件。
type DesktopConfig struct {
	Enabled      bool          `yaml:"enabled"`
	IdleTimeout  time.Duration `yaml:"idle_timeout"`
	MaxLifetime  time.Duration `yaml:"max_lifetime"`
	MaxSessions  int           `yaml:"max_sessions"`
	Clipboard    bool          `yaml:"clipboard"`
	FileTransfer bool          `yaml:"file_transfer"`
}

// ShellConfig 控制管理台里的交互式终端。
type ShellConfig struct {
	Enabled     bool          `yaml:"enabled"`
	IdleTimeout time.Duration `yaml:"idle_timeout"`
	MaxLifetime time.Duration `yaml:"max_lifetime"`
	MaxSessions int           `yaml:"max_sessions"`
}

// Default 返回全量默认值。单元测试和未提供配置文件时使用。
func Default() *Config {
	return &Config{
		App: AppConfig{Name: "nwatch"},
		Server: ServerConfig{
			Host:              "127.0.0.1",
			Port:              8080,
			ReadHeaderTimeout: 5 * time.Second,
			IdleTimeout:       60 * time.Second,
			MaxHeaderBytes:    1 << 20,
			ShutdownTimeout:   30 * time.Second,
			TrustedProxies:    []string{},
		},
		Database: DatabaseConfig{
			Enabled:         true,
			Driver:          "sqlite",
			Path:            "app.db",
			MaxOpenConns:    8,
			MaxIdleConns:    4,
			ConnMaxLifetime: time.Hour,
			BatchSize:       100,
			SQLite: SQLiteConfig{
				ForeignKeys: true,
				BusyTimeout: 5 * time.Second,
				JournalMode: "WAL",
			},
		},
		Scheduler: SchedulerConfig{WorkerCount: 20, ScanInterval: time.Second, QueueSize: 200},
		Monitor:   MonitorConfig{DefaultTimeout: 5 * time.Second, DefaultInterval: 60 * time.Second},
		History: HistoryConfig{
			CheckRetentionDays:      7,
			EventRetentionDays:      365,
			MetricRetentionDays:     90,
			HourMetricRetentionDays: 730,
			RunRetentionDays:        DefaultRunRetentionDays,
			RunExpireAction:         RunExpireDelete,
		},
		Security: SecurityConfig{Username: "admin", JWTTTL: 24 * time.Hour},
		Logging:  LoggingConfig{Level: "info", Format: "json"},
		Backup:   BackupConfig{Enabled: true, Dir: "./data/backups", RetentionDays: 7, Hour: 3},
		Mail:     MailConfig{Port: 587, Encryption: "starttls"},
		Shell: ShellConfig{
			Enabled:     true,
			IdleTimeout: 15 * time.Minute,
			MaxLifetime: 4 * time.Hour,
			MaxSessions: 8,
		},
		Service:    ServiceConfig{Enabled: true},
		Docker:     DockerConfig{Enabled: true},
		Kubernetes: KubernetesConfig{Enabled: true},
		Files:      FilesConfig{Enabled: true, MaxUploadMB: 2048},
		Download:   DownloadConfig{Enabled: true, MaxConcurrent: 3, MaxFileMB: 20480, Torrent: true},
		Remote: RemoteConfig{
			Enabled:     true,
			IdleTimeout: 15 * time.Minute,
			MaxLifetime: 4 * time.Hour,
			MaxSessions: 8,
		},
		Desktop: DesktopConfig{
			Enabled:      true,
			IdleTimeout:  15 * time.Minute,
			MaxLifetime:  4 * time.Hour,
			MaxSessions:  8,
			Clipboard:    true,
			FileTransfer: true,
		},
	}
}

// Addr 返回 HTTP 监听地址。
func (c *Config) Addr() string {
	return fmt.Sprintf("%s:%d", c.Server.Host, c.Server.Port)
}

// Normalize 补全默认值并校验非法配置。返回首个错误。
func (c *Config) Normalize() error {
	if c.Server.Host == "" {
		c.Server.Host = "127.0.0.1"
	}
	if c.Server.Port == 0 {
		c.Server.Port = 8080
	}
	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return fmt.Errorf("server.port 需在 1—65535 之间")
	}
	if c.Server.ReadHeaderTimeout <= 0 {
		c.Server.ReadHeaderTimeout = 5 * time.Second
	}
	if c.Server.IdleTimeout <= 0 {
		c.Server.IdleTimeout = 60 * time.Second
	}
	if c.Server.MaxHeaderBytes <= 0 {
		c.Server.MaxHeaderBytes = 1 << 20
	}
	if c.Server.ShutdownTimeout <= 0 {
		c.Server.ShutdownTimeout = 30 * time.Second
	}
	if c.Database.Driver == "" {
		c.Database.Driver = "sqlite"
	}
	switch c.Database.Driver {
	case "sqlite", "mysql", "postgres", "pgsql", "sqlserver":
	default:
		return fmt.Errorf("database.driver 仅支持 sqlite、mysql、postgres、sqlserver")
	}
	if !c.Database.Enabled {
		return c.normalizeCommon()
	}
	if c.Database.Driver != "sqlite" && c.Database.DSN == "" {
		return fmt.Errorf("网络数据库必须在 database.dsn 或 APP_DATABASE_DSN 提供连接串")
	}
	if c.Database.Path == "" {
		c.Database.Path = "app.db"
	}
	if c.Database.MaxOpenConns <= 0 {
		if c.Database.Driver == "sqlite" {
			c.Database.MaxOpenConns = 1
		} else {
			c.Database.MaxOpenConns = 10
		}
	}
	if c.Database.MaxIdleConns <= 0 {
		if c.Database.Driver == "sqlite" {
			c.Database.MaxIdleConns = 1
		} else {
			c.Database.MaxIdleConns = 5
		}
	}
	if c.Database.MaxIdleConns > c.Database.MaxOpenConns {
		c.Database.MaxIdleConns = c.Database.MaxOpenConns
	}
	if c.Database.ConnMaxLifetime <= 0 {
		c.Database.ConnMaxLifetime = 30 * time.Minute
	}
	if c.Database.BatchSize <= 0 {
		c.Database.BatchSize = 100
	}
	if c.Database.SQLite.BusyTimeout <= 0 {
		c.Database.SQLite.BusyTimeout = 5 * time.Second
	}
	if c.Database.SQLite.JournalMode == "" {
		// 记录的默认值覆盖：既有部署依赖 WAL，保留 WAL 为项目默认（见 docs/decisions.md）。
		c.Database.SQLite.JournalMode = "WAL"
	}
	return c.normalizeCommon()
}

func (c *Config) normalizeCommon() error {
	if c.Scheduler.WorkerCount <= 0 {
		c.Scheduler.WorkerCount = 20
	}
	if c.Scheduler.ScanInterval <= 0 {
		c.Scheduler.ScanInterval = time.Second
	}
	if c.Scheduler.QueueSize <= 0 {
		c.Scheduler.QueueSize = 200
	}
	if c.Monitor.DefaultTimeout <= 0 {
		c.Monitor.DefaultTimeout = 5 * time.Second
	}
	if c.Monitor.DefaultInterval <= 0 {
		c.Monitor.DefaultInterval = 60 * time.Second
	}
	if c.History.CheckRetentionDays <= 0 {
		c.History.CheckRetentionDays = 7
	}
	if c.History.EventRetentionDays <= 0 {
		c.History.EventRetentionDays = 365
	}
	if c.History.MetricRetentionDays <= 0 {
		c.History.MetricRetentionDays = 90
	}
	if c.History.HourMetricRetentionDays <= 0 {
		c.History.HourMetricRetentionDays = 730
	}
	if c.History.RunRetentionDays <= 0 {
		c.History.RunRetentionDays = DefaultRunRetentionDays
	}
	c.History.RunExpireAction = strings.ToLower(strings.TrimSpace(c.History.RunExpireAction))
	if c.History.RunExpireAction == "" {
		c.History.RunExpireAction = RunExpireDelete
	}
	if !ValidRunExpireAction(c.History.RunExpireAction) {
		return fmt.Errorf("history.run_expire_action 仅支持 delete、archive")
	}
	if c.Security.Username == "" {
		c.Security.Username = "admin"
	}
	if c.Security.JWTTTL <= 0 {
		c.Security.JWTTTL = 24 * time.Hour
	}
	if c.Logging.Level == "" {
		c.Logging.Level = "info"
	}
	switch c.Logging.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("logging.level 仅支持 debug、info、warn、error")
	}
	if c.Logging.Format == "" {
		c.Logging.Format = "json"
	}
	if c.Backup.Dir == "" {
		c.Backup.Dir = "./data/backups"
	}
	if c.Backup.RetentionDays <= 0 {
		c.Backup.RetentionDays = 7
	}
	switch lower := strings.TrimSpace(strings.ToLower(c.Mail.Encryption)); lower {
	case "ssl", "tls", "smtps":
		c.Mail.Encryption = "ssl"
	case "none", "plain", "off":
		c.Mail.Encryption = "none"
	default:
		c.Mail.Encryption = "starttls"
	}
	if c.Mail.Port <= 0 {
		if c.Mail.Encryption == "ssl" {
			c.Mail.Port = 465
		} else {
			c.Mail.Port = 587
		}
	}
	if c.Shell.IdleTimeout < time.Minute {
		c.Shell.IdleTimeout = 15 * time.Minute
	}
	if c.Shell.MaxLifetime < 10*time.Minute {
		c.Shell.MaxLifetime = 4 * time.Hour
	}
	if c.Shell.MaxLifetime < c.Shell.IdleTimeout {
		c.Shell.MaxLifetime = c.Shell.IdleTimeout
	}
	if c.Shell.MaxSessions <= 0 {
		c.Shell.MaxSessions = 8
	}
	if c.Shell.MaxSessions > 32 {
		c.Shell.MaxSessions = 32
	}
	c.Kubernetes.Context = strings.TrimSpace(c.Kubernetes.Context)
	c.Kubernetes.Kubeconfig = strings.TrimSpace(c.Kubernetes.Kubeconfig)
	return c.normalizeFiles()
}

func (c *Config) normalizeFiles() error {
	if c.Files.MaxUploadMB <= 0 {
		c.Files.MaxUploadMB = 2048
	}
	if c.Files.MaxUploadMB > 2048 {
		return fmt.Errorf("files.max_upload_mb 不能超过 2048（2GB）")
	}
	var roots []string
	seen := map[string]struct{}{}
	for _, raw := range c.Files.Roots {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if !filepath.IsAbs(raw) {
			if strings.TrimSpace(c.App.BaseDir) == "" {
				return fmt.Errorf("files.roots 使用相对路径时必须能确定程序目录: %s", raw)
			}
			raw = filepath.Join(c.App.BaseDir, raw)
		}
		raw = filepath.Clean(raw)
		real, err := filepath.EvalSymlinks(raw)
		if err != nil {
			return fmt.Errorf("files.roots 必须是已存在的目录: %s", raw)
		}
		info, err := os.Stat(real)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("files.roots 必须是已存在的目录: %s", raw)
		}
		real = filepath.Clean(real)
		key := real
		if runtime.GOOS == "windows" {
			key = strings.ToLower(real)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		roots = append(roots, real)
	}
	c.Files.Roots = roots
	return c.normalizeDownload()
}

func (c *Config) normalizeDownload() error {
	if c.Download.MaxConcurrent <= 0 {
		c.Download.MaxConcurrent = 3
	}
	if c.Download.MaxConcurrent > 8 {
		c.Download.MaxConcurrent = 8
	}
	if c.Download.MaxFileMB < 0 {
		return fmt.Errorf("download.max_file_mb 不能为负数")
	}
	if c.Download.MaxFileMB == 0 {
		c.Download.MaxFileMB = 20480
	}
	dir := strings.TrimSpace(c.Download.Dir)
	if dir != "" && !filepath.IsAbs(dir) {
		if strings.TrimSpace(c.App.BaseDir) == "" && strings.TrimSpace(c.App.DataDir) == "" {
			return fmt.Errorf("download.dir 使用相对路径时必须能确定程序目录")
		}
		base := c.App.DataDir
		if base == "" {
			base = c.App.BaseDir
		}
		dir = filepath.Join(base, dir)
	}
	if dir != "" {
		c.Download.Dir = filepath.Clean(dir)
	}
	return c.normalizeRemote()
}

func (c *Config) normalizeRemote() error {
	if c.Remote.IdleTimeout < time.Minute {
		c.Remote.IdleTimeout = 15 * time.Minute
	}
	if c.Remote.MaxLifetime < 10*time.Minute {
		c.Remote.MaxLifetime = 4 * time.Hour
	}
	if c.Remote.MaxLifetime < c.Remote.IdleTimeout {
		c.Remote.MaxLifetime = c.Remote.IdleTimeout
	}
	if c.Remote.MaxSessions <= 0 {
		c.Remote.MaxSessions = 8
	}
	if c.Remote.MaxSessions > 32 {
		c.Remote.MaxSessions = 32
	}
	return c.normalizeDesktop()
}

func (c *Config) normalizeDesktop() error {
	if c.Desktop.IdleTimeout < time.Minute {
		c.Desktop.IdleTimeout = 15 * time.Minute
	}
	if c.Desktop.MaxLifetime < 10*time.Minute {
		c.Desktop.MaxLifetime = 4 * time.Hour
	}
	if c.Desktop.MaxLifetime < c.Desktop.IdleTimeout {
		c.Desktop.MaxLifetime = c.Desktop.IdleTimeout
	}
	if c.Desktop.MaxSessions <= 0 {
		c.Desktop.MaxSessions = 8
	}
	if c.Desktop.MaxSessions > 32 {
		c.Desktop.MaxSessions = 32
	}
	return nil
}
