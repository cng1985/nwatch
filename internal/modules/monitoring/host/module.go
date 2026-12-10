package host

import (
	"go.uber.org/fx"
)

// Module 采集本机 CPU、内存、磁盘和进程，并注册主机资源查询路由。
var Module = fx.Module("host",
	fx.Provide(
		NewCollector,
		NewSampler,
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
	fx.Invoke(func(*Sampler) {}),
)
