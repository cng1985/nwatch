package logview

import "github.com/cng1985/nwatch/internal/platform/logging"

// LogSearch 是运行日志分页查询参数。
type LogSearch struct {
	Level    string `form:"level"`
	Keyword  string `form:"keyword"`
	Page     int    `form:"page"`
	PageSize int    `form:"pageSize"`
}

// LogSimple 是运行日志列表行。
type LogSimple = logging.AppLog
