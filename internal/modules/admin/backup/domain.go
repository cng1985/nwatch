// Package backup 提供数据库备份与配置导入导出业务。
package backup

// BackupRequest 是手动备份与下载的动作参数。下载不接受客户端指定路径。
type BackupRequest struct{}

// BackupFileResponse 是手动备份结果，返回备份文件位置。
// Path 只给下载适配使用，不进入 JSON。
type BackupFileResponse struct {
	File string `json:"file"`
	Name string `json:"name,omitempty"`
	Path string `json:"-"`
}

// BackupOKResponse 是导入动作回执。
type BackupOKResponse struct {
	OK bool `json:"ok"`
}

// ExportRequest 是配置导出参数。
type ExportRequest struct {
	IncludeSecrets bool `form:"includeSecrets"`
}

// ImportRequest 是配置导入参数，内嵌导出文件结构，内容由 Controller 绑定。
type ImportRequest struct {
	Bundle
}

// ExportResponse 是配置导出结果。
type ExportResponse = Bundle
