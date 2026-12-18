package desktop

import (
	"context"
	stderrors "errors"
	"io"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/cng1985/nwatch/internal/platform/response"
)

// Resource 编排远程桌面主机和会话。
type Resource struct {
	hub *Hub
}

func NewResource(hub *Hub) *Resource {
	return &Resource{hub: hub}
}

func (r *Resource) Info(context.Context) (response.Response[Info], error) {
	opts := r.hub.opts
	return response.OK(Info{
		Enabled:        opts.Enabled,
		MaxSessions:    opts.MaxSessions,
		IdleTimeoutSec: int(opts.IdleTimeout.Seconds()),
		MaxLifetimeSec: int(opts.MaxLifetime.Seconds()),
		Clipboard:      opts.Enabled && opts.Clipboard,
		FileTransfer:   opts.Enabled && opts.FileTransfer,
		MaxUploadMB:    int(r.hub.maxUpload() >> 20),
	}), nil
}

func (r *Resource) BeginUpload(_ context.Context, id string) (response.Response[UploadBegin], error) {
	batch, err := r.hub.BeginUpload(id)
	if err != nil {
		return response.Response[UploadBegin]{}, mapTransfer(err)
	}
	return response.OK(UploadBegin{Batch: batch}), nil
}

func (r *Resource) WriteUpload(_ context.Context, id, batch, rel string, offset int64, dir bool, body io.Reader) (response.Response[UploadPart], error) {
	size, err := r.hub.WriteUpload(id, batch, rel, offset, dir, body)
	if err != nil {
		return response.Response[UploadPart]{}, mapTransfer(err)
	}
	return response.OK(UploadPart{Size: size}), nil
}

func (r *Resource) CommitUpload(_ context.Context, id, batch, owner string) (response.Response[UploadResult], error) {
	result, err := r.hub.CommitUpload(id, batch, owner)
	if err != nil {
		return response.Response[UploadResult]{}, mapTransfer(err)
	}
	return response.OK(result), nil
}

func (r *Resource) CancelUpload(_ context.Context, id, batch string) (response.Response[map[string]bool], error) {
	r.hub.CancelUpload(id, batch)
	return response.OK(map[string]bool{"cancelled": true}), nil
}

func (r *Resource) DownloadTicket(_ context.Context, id, owner string, index int) (response.Response[DownloadTicket], error) {
	probe, err := r.hub.OpenDownload(id, index)
	if err != nil {
		return response.Response[DownloadTicket]{}, mapTransfer(err)
	}
	probe.Close()
	ticket, err := r.hub.IssueDownload(id, index, owner)
	if err != nil {
		return response.Response[DownloadTicket]{}, mapTransfer(err)
	}
	return response.OK(DownloadTicket{Ticket: ticket}), nil
}

func mapTransfer(err error) error {
	switch {
	case err == nil:
		return nil
	case stderrors.Is(err, ErrNotFound):
		return errors.NotFound("会话不存在或已断开")
	case stderrors.Is(err, ErrTransferOff), stderrors.Is(err, ErrClipOff), stderrors.Is(err, ErrDisabled):
		return errors.Forbidden(err.Error())
	case stderrors.Is(err, ErrUploadBig), stderrors.Is(err, ErrUploadFull):
		return errors.TooLarge(err.Error())
	case stderrors.Is(err, ErrUploadBusy), stderrors.Is(err, ErrUploadOffset), stderrors.Is(err, ErrClipNotReady), stderrors.Is(err, ErrClipChanged):
		return errors.Conflict(err.Error())
	case stderrors.Is(err, ErrUploadGone), stderrors.Is(err, ErrUploadPath), stderrors.Is(err, ErrUploadMany), stderrors.Is(err, ErrUploadEmpty),
		stderrors.Is(err, ErrClipName), stderrors.Is(err, ErrClipNoFiles), stderrors.Is(err, ErrClipNoStream), stderrors.Is(err, ErrClipRefused):
		return errors.BadRequest(err.Error())
	case stderrors.Is(err, ErrClipTimeout), stderrors.Is(err, errClosed):
		return errors.Unavailable(err.Error())
	default:
		slog.Warn("远程桌面传文件失败", "err", err.Error())
		return errors.Unavailable("远程桌面传文件失败")
	}
}

func (r *Resource) ListHosts(_ context.Context, q string) (response.Response[[]HostResponse], error) {
	rows, err := r.hub.repo.ListHosts(q)
	if err != nil {
		return response.Response[[]HostResponse]{}, errors.Unavailable("读取远程桌面失败")
	}
	out := make([]HostResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.View())
	}
	return response.OK(out), nil
}

func (r *Resource) CreateHost(_ context.Context, owner string, input *HostRequest) (response.Response[HostResponse], error) {
	row, err := r.prepareHost(Host{}, input, true)
	if err != nil {
		return response.Response[HostResponse]{}, err
	}
	row.CreatedBy = owner
	if err := r.hub.repo.SaveHost(&row); err != nil {
		return response.Response[HostResponse]{}, errors.Unavailable("保存远程桌面失败")
	}
	return response.OK(row.View()), nil
}

func (r *Resource) UpdateHost(_ context.Context, id uint, input *HostRequest) (response.Response[HostResponse], error) {
	current, err := r.hub.repo.GetHost(id)
	if err != nil {
		return response.Response[HostResponse]{}, mapMissing(err)
	}
	row, err := r.prepareHost(current, input, false)
	if err != nil {
		return response.Response[HostResponse]{}, err
	}
	row.ID = current.ID
	row.CreatedAt = current.CreatedAt
	row.CreatedBy = current.CreatedBy
	if row.Address != current.Address || row.Port != current.Port || row.Username != current.Username || row.Domain != current.Domain || row.PasswordEnc != current.PasswordEnc {
		r.hub.DropHost(id)
	}
	if err := r.hub.repo.SaveHost(&row); err != nil {
		return response.Response[HostResponse]{}, errors.Unavailable("保存远程桌面失败")
	}
	return response.OK(row.View()), nil
}

func (r *Resource) DeleteHost(_ context.Context, id uint) (response.Response[map[string]bool], error) {
	if _, err := r.hub.repo.GetHost(id); err != nil {
		return response.Response[map[string]bool]{}, mapMissing(err)
	}
	r.hub.DropHost(id)
	if err := r.hub.repo.DeleteHost(id); err != nil {
		return response.Response[map[string]bool]{}, errors.Unavailable("删除远程桌面失败")
	}
	return response.OK(map[string]bool{"deleted": true}), nil
}

func (r *Resource) Connect(ctx context.Context, owner string, input *ConnectRequest) (response.Response[ConnectResponse], error) {
	if input == nil || input.HostID == 0 {
		return response.Response[ConnectResponse]{}, errors.BadRequest("请选择主机")
	}
	if utf8.RuneCountInString(input.Password) > 256 {
		return response.Response[ConnectResponse]{}, errors.BadRequest("密码过长")
	}
	host, err := r.hub.repo.GetHost(input.HostID)
	if err != nil {
		return response.Response[ConnectResponse]{}, mapMissing(err)
	}
	width, height := clampSize(input.Width, input.Height)
	id, ticket, err := r.hub.Open(ctx, host, owner, input.Password, width, height)
	if err != nil {
		return response.Response[ConnectResponse]{}, mapConnect(err)
	}
	if sess, err := r.hub.Get(id); err == nil {
		width, height = sess.Size()
	}
	return response.OK(ConnectResponse{
		SessionID: id,
		Ticket:    ticket,
		HostID:    host.ID,
		Name:      host.Name,
		Host:      host.Address,
		Port:      host.Port,
		Username:  host.Username,
		Domain:    host.Domain,
		Width:     width,
		Height:    height,
	}), nil
}

func (r *Resource) Disconnect(_ context.Context, id string) (response.Response[map[string]bool], error) {
	if err := r.hub.CloseSession(id); err != nil {
		return response.Response[map[string]bool]{}, mapConnect(err)
	}
	return response.OK(map[string]bool{"closed": true}), nil
}

func (r *Resource) Ticket(_ context.Context, id string) (response.Response[map[string]string], error) {
	ticket, err := r.hub.Issue(id)
	if err != nil {
		return response.Response[map[string]string]{}, mapConnect(err)
	}
	return response.OK(map[string]string{"ticket": ticket}), nil
}

func (r *Resource) prepareHost(current Host, input *HostRequest, create bool) (Host, error) {
	if input == nil {
		return Host{}, errors.BadRequest("请求格式不正确")
	}
	name, err := cleanName(input.Name)
	if err != nil {
		return Host{}, err
	}
	address, err := cleanAddress(input.Host)
	if err != nil {
		return Host{}, err
	}
	port := input.Port
	if port == 0 {
		port = 3389
	}
	if port < 1 || port > 65535 {
		return Host{}, errors.BadRequest("端口不正确")
	}
	username := strings.TrimSpace(input.Username)
	if username == "" || len(username) > 64 || strings.ContainsAny(username, " \t\r\n") {
		return Host{}, errors.BadRequest("请填写用户名")
	}
	domain, err := cleanDomain(input.Domain)
	if err != nil {
		return Host{}, err
	}
	password := input.Password
	if utf8.RuneCountInString(password) > 256 {
		return Host{}, errors.BadRequest("密码过长")
	}
	row := current
	row.Name = name
	row.Address = address
	row.Port = port
	row.Username = username
	row.Domain = domain
	if password == "" {
		if create || current.PasswordEnc == "" {
			return Host{}, errors.BadRequest("请输入密码")
		}
		row.PasswordEnc = current.PasswordEnc
		return row, nil
	}
	sealed, err := seal(r.hub.secret, password)
	if err != nil {
		return Host{}, errors.Internal("保存远程桌面失败")
	}
	row.PasswordEnc = sealed
	return row, nil
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsRune(name, 0) {
		return "", errors.BadRequest("请填写 1 到 80 个字的名称")
	}
	return name, nil
}

func cleanAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.Trim(raw, "[]")
	if raw == "" || len(raw) > 255 || strings.ContainsAny(raw, " \t\r\n/@") {
		return "", errors.BadRequest("请填写主机地址")
	}
	return raw, nil
}

func cleanDomain(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if len(raw) > 64 || strings.ContainsAny(raw, " \t\r\n\\/") {
		return "", errors.BadRequest("域名不正确")
	}
	return raw, nil
}

func mapMissing(err error) error {
	if err == ErrNotFound {
		return errors.NotFound("记录不存在")
	}
	return errors.Unavailable("读取失败")
}

func mapConnect(err error) error {
	switch {
	case err == nil:
		return nil
	case stderrors.Is(err, ErrDisabled):
		return errors.Forbidden(err.Error())
	case stderrors.Is(err, ErrBusy):
		return errors.Conflict(err.Error())
	case stderrors.Is(err, ErrNotFound):
		return errors.NotFound("会话不存在或已断开")
	case stderrors.Is(err, ErrNoPassword):
		return errors.BadRequest(err.Error())
	case stderrors.Is(err, ErrSecret):
		return errors.Unavailable(err.Error())
	case stderrors.Is(err, ErrBadLogin):
		return errors.BadRequest(err.Error())
	case stderrors.Is(err, ErrTimeout), stderrors.Is(err, context.DeadlineExceeded):
		return errors.Unavailable("连接 Windows 主机超时")
	default:
		slog.Warn("远程桌面连接失败", "err", err.Error())
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "connection refused") || strings.Contains(msg, "i/o timeout") || strings.Contains(msg, "no such host") || strings.Contains(msg, "network is unreachable") || strings.Contains(msg, "connect:") {
			return errors.Unavailable("无法连接这台 Windows 主机")
		}
		return errors.Unavailable("无法打开远程桌面")
	}
}
