package download

import (
	"context"
	stderrors "errors"
	"io"

	"github.com/cng1985/nwatch/internal/platform/domain"
	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/cng1985/nwatch/internal/platform/response"
)

// ListResponse 是任务列表。
type ListResponse struct {
	Enabled bool   `json:"enabled"`
	Dir     string `json:"dir"`
	Torrent bool   `json:"torrent"`
	Items   []Task `json:"items"`
}

// CreateRequest 是添加链接的参数。
type CreateRequest struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

// Resource 编排离线下载业务。
type Resource struct {
	engine *Engine
}

func NewResource(engine *Engine) *Resource {
	return &Resource{engine: engine}
}

// List 返回下载任务。
func (r *Resource) List(context.Context) (response.Response[ListResponse], error) {
	enabled, dir, torrent := r.engine.Info()
	items := r.engine.List()
	if items == nil {
		items = []Task{}
	}
	return response.OK(ListResponse{Enabled: enabled, Dir: dir, Torrent: torrent, Items: items}), nil
}

// Create 添加 HTTP、HTTPS、FTP 或磁力链接。
func (r *Resource) Create(ctx context.Context, request *CreateRequest) (response.Response[Task], error) {
	if request == nil {
		return response.Response[Task]{}, errors.BadRequest("请求格式不正确")
	}
	task, err := r.engine.Add(request.URL, request.Name, actor(ctx))
	if err != nil {
		return response.Response[Task]{}, mapError(err)
	}
	return response.OK(*task), nil
}

// CreateTorrent 添加上传的种子文件。
func (r *Resource) CreateTorrent(ctx context.Context, name string, body io.Reader) (response.Response[Task], error) {
	data, err := io.ReadAll(io.LimitReader(body, 8<<20+1))
	if err != nil {
		return response.Response[Task]{}, errors.BadRequest("读取种子失败")
	}
	if len(data) > 8<<20 {
		return response.Response[Task]{}, errors.TooLarge("种子文件不能超过 8MB")
	}
	task, err := r.engine.AddTorrent(name, actor(ctx), data)
	if err != nil {
		return response.Response[Task]{}, mapError(err)
	}
	return response.OK(*task), nil
}

// Pause 暂停任务。
func (r *Resource) Pause(_ context.Context, id uint) (response.Response[struct{}], error) {
	if err := r.engine.Pause(id); err != nil {
		return response.Response[struct{}]{}, mapError(err)
	}
	return response.OK(struct{}{}), nil
}

// Resume 继续任务。
func (r *Resource) Resume(_ context.Context, id uint) (response.Response[struct{}], error) {
	if err := r.engine.Resume(id); err != nil {
		return response.Response[struct{}]{}, mapError(err)
	}
	return response.OK(struct{}{}), nil
}

// Delete 删除任务和已下载的文件。
func (r *Resource) Delete(_ context.Context, id uint) (response.Response[struct{}], error) {
	if err := r.engine.Delete(id, true); err != nil {
		return response.Response[struct{}]{}, mapError(err)
	}
	return response.OK(struct{}{}), nil
}

func actor(ctx context.Context) string {
	if scope := domain.FromContext(ctx); scope != nil {
		return scope.Username
	}
	return ""
}

func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case stderrors.Is(err, errDisabled), stderrors.Is(err, errTorrent):
		return errors.Forbidden(err.Error())
	case stderrors.Is(err, errBadURL), stderrors.Is(err, errState), stderrors.Is(err, errBadFile), stderrors.Is(err, errTooMany):
		return errors.BadRequest(err.Error())
	case stderrors.Is(err, errNotFound):
		return errors.NotFound(err.Error())
	case stderrors.Is(err, errTooLarge):
		return errors.TooLarge(err.Error())
	default:
		return errors.Unavailable(publicError(err))
	}
}
