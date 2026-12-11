package files

import (
	"context"
	stderrors "errors"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/cng1985/nwatch/internal/platform/domain"
	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/cng1985/nwatch/internal/platform/response"
)

// ListSearch 是目录列表查询参数。
type ListSearch struct {
	Path   string `form:"path"`
	Hidden string `form:"hidden"`
}

// MkdirRequest 是新建文件夹参数。
type MkdirRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// RenameRequest 是重命名参数。
type RenameRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// DeleteRequest 是删除参数。
type DeleteRequest struct {
	Paths []string `json:"paths"`
}

// DownloadRequest 是下载参数。
type DownloadRequest struct {
	Path  string   `json:"path"`
	Paths []string `json:"paths"`
}

// PreviewSearch 是预览查询参数。
type PreviewSearch struct {
	Path string `form:"path"`
}

// Resource 编排电脑文件夹业务。
type Resource struct {
	svc *Service
}

func NewResource(svc *Service) *Resource {
	return &Resource{svc: svc}
}

// Places 返回快捷位置和磁盘。
func (r *Resource) Places(context.Context) (response.Response[PlacesResult], error) {
	return response.OK(r.svc.Places()), nil
}

// List 列出目录。
func (r *Resource) List(_ context.Context, search *ListSearch) (response.Response[ListResult], error) {
	if search == nil {
		return response.Response[ListResult]{}, errors.BadRequest("请求格式不正确")
	}
	result, err := r.svc.List(search.Path, showHidden(search.Hidden))
	if err != nil {
		return response.Response[ListResult]{}, fileError(err)
	}
	return response.OK(result), nil
}

// Mkdir 新建文件夹。
func (r *Resource) Mkdir(ctx context.Context, request *MkdirRequest) (response.Response[Entry], error) {
	if request == nil {
		return response.Response[Entry]{}, errors.BadRequest("请求格式不正确")
	}
	entry, err := r.svc.Mkdir(request.Path, request.Name)
	if err != nil {
		return response.Response[Entry]{}, fileError(err)
	}
	slog.Info("新建文件夹", "user", actor(ctx), "path", entry.Path)
	return response.OK(entry), nil
}

// Rename 重命名。
func (r *Resource) Rename(ctx context.Context, request *RenameRequest) (response.Response[Entry], error) {
	if request == nil {
		return response.Response[Entry]{}, errors.BadRequest("请求格式不正确")
	}
	entry, err := r.svc.Rename(request.Path, request.Name)
	if err != nil {
		return response.Response[Entry]{}, fileError(err)
	}
	slog.Info("重命名文件", "user", actor(ctx), "from", request.Path, "to", entry.Path)
	return response.OK(entry), nil
}

// Delete 删除文件或文件夹。
func (r *Resource) Delete(ctx context.Context, request *DeleteRequest) (response.Response[DeleteResult], error) {
	if request == nil {
		return response.Response[DeleteResult]{}, errors.BadRequest("请求格式不正确")
	}
	result, err := r.svc.Delete(request.Paths)
	if err != nil {
		return response.Response[DeleteResult]{}, fileError(err)
	}
	shown := request.Paths
	if len(shown) > 20 {
		shown = shown[:20]
	}
	slog.Info("删除文件", "user", actor(ctx), "deleted", result.Deleted, "failed", len(result.Failed), "paths", strings.Join(shown, ", "))
	return response.OK(result), nil
}

// Preview 返回页面可展示的文件内容。
func (r *Resource) Preview(_ context.Context, search *PreviewSearch) (response.Response[Preview], error) {
	if search == nil || strings.TrimSpace(search.Path) == "" {
		return response.Response[Preview]{}, errors.BadRequest("请选择文件")
	}
	result, err := r.svc.Preview(search.Path)
	if err != nil {
		return response.Response[Preview]{}, fileError(err)
	}
	return response.OK(result), nil
}

// BeginUpload 开始一次上传。
func (r *Resource) BeginUpload(_ context.Context, dir string) (*Upload, error) {
	up, err := r.svc.BeginUpload(dir)
	if err != nil {
		return nil, fileError(err)
	}
	return up, nil
}

// SaveUpload 写入上传中的一个文件。
func (r *Resource) SaveUpload(up *Upload, name string, body io.Reader) error {
	if err := up.Save(name, body); err != nil {
		return fileError(err)
	}
	return nil
}

// FinishUpload 结束上传并记录日志。
func (r *Resource) FinishUpload(ctx context.Context, up *Upload) (response.Response[UploadResult], error) {
	result := up.Result()
	slog.Info("上传文件", "user", actor(ctx), "dir", result.Dir, "count", result.Saved, "bytes", result.Bytes)
	return response.OK(result), nil
}

// OpenResume 打开或继续一个断点续传。
func (r *Resource) OpenResume(_ context.Context, dir, name string, size int64) (response.Response[Resume], error) {
	result, err := r.svc.OpenResume(dir, name, size)
	if err != nil {
		return response.Response[Resume]{}, fileError(err)
	}
	return response.OK(result), nil
}

// WriteResume 写入断点续传的一段。
func (r *Resource) WriteResume(ctx context.Context, dir, name string, offset int64, body io.Reader) (response.Response[Resume], error) {
	result, err := r.svc.WriteResume(dir, name, offset, body)
	if err != nil {
		return response.Response[Resume]{}, fileError(err)
	}
	if result.Done {
		slog.Info("上传文件", "user", actor(ctx), "dir", dir, "name", name, "bytes", result.Size)
	}
	return response.OK(result), nil
}

// PrepareDownload 检查下载路径。文件夹和多项会在随后打包。
func (r *Resource) PrepareDownload(_ context.Context, request *DownloadRequest) (Bundle, error) {
	if request == nil {
		return Bundle{}, errors.BadRequest("请选择要下载的文件")
	}
	paths := request.Paths
	if len(paths) == 0 && strings.TrimSpace(request.Path) != "" {
		paths = []string{request.Path}
	}
	bundle, err := r.svc.Bundle(paths)
	if err != nil {
		return Bundle{}, fileError(err)
	}
	return bundle, nil
}

// OpenRaw 打开图片或 PDF。
func (r *Resource) OpenRaw(_ context.Context, path string) (*os.File, os.FileInfo, error) {
	file, info, err := r.svc.OpenRaw(path)
	if err != nil {
		return nil, nil, fileError(err)
	}
	return file, info, nil
}

func showHidden(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func actor(ctx context.Context) string {
	if scope := domain.FromContext(ctx); scope != nil {
		return scope.Username
	}
	return ""
}

func fileError(err error) error {
	switch {
	case err == nil:
		return nil
	case stderrors.Is(err, ErrDisabled):
		return errors.Forbidden(err.Error())
	case stderrors.Is(err, ErrBadPath), stderrors.Is(err, ErrNotDir), stderrors.Is(err, ErrExists), stderrors.Is(err, ErrProtected), stderrors.Is(err, ErrTooMany), stderrors.Is(err, ErrPreview):
		return errors.BadRequest(err.Error())
	case stderrors.Is(err, ErrNotFound):
		return errors.NotFound(err.Error())
	case stderrors.Is(err, ErrOutside), stderrors.Is(err, ErrDenied):
		return errors.Forbidden(err.Error())
	case stderrors.Is(err, ErrTooLarge):
		return errors.TooLarge(err.Error())
	case stderrors.Is(err, ErrOffset):
		return errors.Conflict(err.Error())
	case os.IsPermission(err):
		return errors.Forbidden(ErrDenied.Error())
	case os.IsNotExist(err):
		return errors.NotFound(ErrNotFound.Error())
	default:
		slog.Warn("文件操作失败", "err", err.Error())
		return errors.Unavailable("文件操作失败")
	}
}
