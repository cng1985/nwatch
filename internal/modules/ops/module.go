// Package ops 组合运维操作分组的子模块：终端、系统服务、Docker、Kubernetes、电脑文件夹、离线下载和远程终端。
package ops

import (
	"github.com/cng1985/nwatch/internal/modules/ops/docker"
	"github.com/cng1985/nwatch/internal/modules/ops/download"
	"github.com/cng1985/nwatch/internal/modules/ops/files"
	"github.com/cng1985/nwatch/internal/modules/ops/kube"
	"github.com/cng1985/nwatch/internal/modules/ops/remote"
	"github.com/cng1985/nwatch/internal/modules/ops/service"
	"github.com/cng1985/nwatch/internal/modules/ops/shell"
	"go.uber.org/fx"
)

// Module 只组合子模块，不包含业务代码。
var Module = fx.Options(
	shell.Module,
	service.Module,
	docker.Module,
	kube.Module,
	files.Module,
	download.Module,
	remote.Module,
)
