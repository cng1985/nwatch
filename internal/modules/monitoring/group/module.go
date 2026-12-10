package group

import (
	"go.uber.org/fx"
)

// Module 注册监控分组业务。
var Module = fx.Module("group",
	fx.Provide(
		NewRepository,
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
)
