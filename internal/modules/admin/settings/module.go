package settings

import (
	"go.uber.org/fx"
)

// Module 注册系统设置业务。
var Module = fx.Module("admin-settings",
	fx.Provide(
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
)
