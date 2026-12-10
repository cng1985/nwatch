# 数据库说明

## 驱动与连接

- 默认 SQLite（纯 Go 驱动，免 CGO），相对路径相对 data-dir 解析。
- 同时支持 mysql、postgres（别名 pgsql）、sqlserver：通过 `database.dsn`/APP_DATABASE_DSN 提供原生连接串。声明矩阵：sqlite、mysql（8.0）、postgres（16）已用同一套测试验证；sqlserver 只实现连接，兼容性未验证（见 docs/decisions.md D9）。
- MySQL 连接串需要 `parseTime=True`，字符集用 utf8mb4。
- 业务 SQL 只用 GORM 的通用语句。列名是保留字时（如 roles.key、cron_runs.trigger）由 GORM 加引号，不手写在条件字符串里；需要冲突更新时用 GORM 的冲突子句，不手写 ON CONFLICT 或 ON DUPLICATE KEY。
- 内置备份（VACUUM INTO）只适用于 SQLite；其他数据库跳过自动备份，手动备份接口返回提示。
- `database.enabled=false` 时不初始化数据库；未知驱动或参数缺失启动失败，不静默回退。

## 迁移

- 受控 AutoMigrate：模型清单集中在 `internal/modules/migrations/migrations.go`，按数据归属登记。
- `app/bootstrap.Migrate` 是全应用最先执行的 Invoke；失败即启动失败。
- 初始化幂等：内置角色（admin/operator/viewer）与管理员账号只在缺失时创建，更新不重置已有数据。

## 数据约定

- 表列 snake_case，固定表名（实体 TableName 显式声明）。
- ID 为正 int64（uint），JSON 数值；创建不接受客户端主键。
- 时间点内部 time.Time，API 带时区 RFC 3339；业务日期按系统时区的自然日。
- 审计列（created_at/updated_at）由服务端维护。
- 删除策略：监控删除级联清理检测记录与指标（同事务）；分组删除解除引用；单据类数据（事件、检测记录、通知日志）保留并按保留天数清理。

## 保留与清理

maintenance 按设置中的保留天数清理：检测记录、事件、指标、小时指标、终端命令审计、运行日志、定时任务执行记录、脚本执行记录。

### 执行记录（cron_runs、script_runs）

- 最长保留天数：`history.run_retention_days`，默认 5；系统配置里保存的 `run_retention_days` 优先。
- 超期处理：`history.run_expire_action`，`delete`（默认）或 `archive`；系统配置里保存的 `run_expire_action` 优先。
- `archive` 把超期记录移入 `cron_runs_archive`、`script_runs_archive`。存档表的列与原表相同，主键沿用原记录的 id，另有带索引的 `archived_at`。每批 200 条，写入存档表和从原表删除在同一个事务里；存档表里已有同 id 的行时跳过。
- 每张表最多 5000 条，超出的最旧记录按同样方式处理。
- 触发时机：每次任务或脚本执行后，以及每小时的 maintenance。实现在 `internal/platform/retention`。
- 存档表不会自动清理，也没有查询接口。
- 存档沿用原 id，依赖数据库允许向自增主键写入指定值；SQLite、MySQL、PostgreSQL 已验证。
