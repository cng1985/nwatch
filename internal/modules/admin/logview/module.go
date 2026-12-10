package logview

import (
	"go.uber.org/fx"
)

// Module 注册运行日志查询业务。
var Module = fx.Module("logview",
	fx.Provide(
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
)
