package dashboard

import (
	"go.uber.org/fx"
)

// Module 注册总览查询业务。
var Module = fx.Module("dashboard",
	fx.Provide(
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
)
