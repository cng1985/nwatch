package kube

import (
	"github.com/cng1985/nwatch/internal/platform/config"
	"go.uber.org/fx"
)

// Module 注册 Kubernetes 控制业务。
var Module = fx.Module("kube",
	fx.Provide(
		newManager,
		NewResource,
		NewController,
	),
	fx.Invoke(RegisterRoutes),
)

func newManager(cfg *config.Config) *Manager {
	return New(Options{
		Enabled:    cfg.Kubernetes.Enabled,
		Context:    cfg.Kubernetes.Context,
		Kubeconfig: cfg.Kubernetes.Kubeconfig,
	})
}
