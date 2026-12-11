package files

import (
	"github.com/cng1985/nwatch/internal/platform/config"
	"github.com/cng1985/nwatch/internal/platform/routing"
	"go.uber.org/fx"
)

// Module 注册电脑文件夹。
var Module = fx.Module("files",
	fx.Provide(
		newService,
		NewResource,
		fx.Annotate(NewController, fx.As(new(routing.Registrar)), fx.ResultTags(`group:"registrars"`)),
	),
)

func newService(cfg *config.Config) *Service {
	max := int64(256) << 20
	roots := []string(nil)
	data := ""
	enabled := true
	if cfg != nil {
		if cfg.Files.MaxUploadMB > 0 {
			max = int64(cfg.Files.MaxUploadMB) << 20
		}
		roots = cfg.Files.Roots
		data = cfg.App.DataDir
		enabled = cfg.Files.Enabled
	}
	return New(Options{Enabled: enabled, MaxUpload: max, Roots: roots, DataDir: data})
}
