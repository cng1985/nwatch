package service

// ServiceListRequest 是系统服务列表查询参数。
type ServiceListRequest struct {
	State string `form:"state"`
	Query string `form:"q"`
}

// ServiceListResponse 是系统服务列表结果。
type ServiceListResponse = ListResult

// ServiceActionRequest 是服务操作参数。
type ServiceActionRequest struct {
	Name   string `json:"name"`
	Action string `json:"action"`
}

// ServiceActionResponse 是服务操作结果。
type ServiceActionResponse struct {
	OK     bool   `json:"ok"`
	Name   string `json:"name"`
	Action string `json:"action"`
}

// ServiceLogsRequest 是服务日志查询参数。
type ServiceLogsRequest struct {
	Name  string `form:"name"`
	Lines int    `form:"lines"`
}

// ServiceLogsResponse 是服务日志结果。
type ServiceLogsResponse = Logs
