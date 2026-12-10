package script

import (
	"go.uber.org/fx"
)

// Module 注册手动脚本执行业务。
var Module = fx.Module("script",
	fx.Provide(
		NewRepository,
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
)
