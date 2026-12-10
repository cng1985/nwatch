package dashboard

// DashboardRequest 是总览查询参数。
type DashboardRequest struct {
	Range string `form:"range"`
}

// DashboardResponse 是总览业务结果。结构由查询引擎定义并作为发布契约。
type DashboardResponse = Summary
