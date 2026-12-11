package remote

import (
	"context"
	"log/slog"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/cng1985/nwatch/internal/platform/response"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Info 是远程终端页面需要的开关。
type Info struct {
	Enabled        bool `json:"enabled"`
	MaxSessions    int  `json:"maxSessions"`
	IdleTimeoutSec int  `json:"idleTimeoutSec"`
	MaxLifetimeSec int  `json:"maxLifetimeSec"`
}

// HostInput 是新建或修改会话的参数。
type HostInput struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	AuthMode string `json:"authMode"`
	Password string `json:"password"`
	KeyID    uint   `json:"keyId"`
}

// KeyInput 是新建或生成证书的参数。
type KeyInput struct {
	Name       string `json:"name"`
	PrivateKey string `json:"privateKey"`
	Passphrase string `json:"passphrase"`
	Type       string `json:"type"`
}

// ConnectInput 是打开远程会话的参数。
type ConnectInput struct {
	HostID        uint   `json:"hostId"`
	Password      string `json:"password"`
	AcceptHostKey bool   `json:"acceptHostKey"`
}

// Resource 编排远程会话和证书。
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
	}), nil
}

func (r *Resource) ListHosts(_ context.Context, q string) (response.Response[[]HostView], error) {
	rows, err := r.hub.repo.ListHosts(q)
	if err != nil {
		return response.Response[[]HostView]{}, errors.Unavailable("读取远程会话失败")
	}
	ids := make([]uint, 0, len(rows))
	for _, row := range rows {
		if row.KeyID > 0 {
			ids = append(ids, row.KeyID)
		}
	}
	names, err := r.hub.repo.KeyNames(ids)
	if err != nil {
		return response.Response[[]HostView]{}, errors.Unavailable("读取远程会话失败")
	}
	out := make([]HostView, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.View(names[row.KeyID]))
	}
	return response.OK(out), nil
}

func (r *Resource) CreateHost(ctx context.Context, owner string, input *HostInput) (response.Response[HostView], error) {
	row, err := r.prepareHost(Host{}, input, true)
	if err != nil {
		return response.Response[HostView]{}, err
	}
	row.CreatedBy = owner
	if err := r.hub.repo.SaveHost(&row); err != nil {
		return response.Response[HostView]{}, errors.Unavailable("保存远程会话失败")
	}
	return response.OK(row.View(r.keyName(row.KeyID))), nil
}

func (r *Resource) UpdateHost(_ context.Context, id uint, input *HostInput) (response.Response[HostView], error) {
	current, err := r.hub.repo.GetHost(id)
	if err != nil {
		return response.Response[HostView]{}, mapMissing(err)
	}
	row, err := r.prepareHost(current, input, false)
	if err != nil {
		return response.Response[HostView]{}, err
	}
	row.ID = current.ID
	row.CreatedAt = current.CreatedAt
	row.CreatedBy = current.CreatedBy
	if row.Address != current.Address || row.Port != current.Port {
		row.HostKey = ""
		row.HostKeyType = ""
	} else {
		row.HostKey = current.HostKey
		row.HostKeyType = current.HostKeyType
	}
	if err := r.hub.repo.SaveHost(&row); err != nil {
		return response.Response[HostView]{}, errors.Unavailable("保存远程会话失败")
	}
	return response.OK(row.View(r.keyName(row.KeyID))), nil
}

func (r *Resource) DeleteHost(_ context.Context, id uint) (response.Response[map[string]bool], error) {
	if _, err := r.hub.repo.GetHost(id); err != nil {
		return response.Response[map[string]bool]{}, mapMissing(err)
	}
	r.hub.DropHost(id)
	if err := r.hub.repo.DeleteHost(id); err != nil {
		return response.Response[map[string]bool]{}, errors.Unavailable("删除远程会话失败")
	}
	return response.OK(map[string]bool{"deleted": true}), nil
}

func (r *Resource) ListKeys(_ context.Context, q string) (response.Response[[]KeyView], error) {
	rows, err := r.hub.repo.ListKeys(q)
	if err != nil {
		return response.Response[[]KeyView]{}, errors.Unavailable("读取登录证书失败")
	}
	out := make([]KeyView, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.View())
	}
	return response.OK(out), nil
}

func (r *Resource) CreateKey(_ context.Context, owner string, input *KeyInput) (response.Response[KeyView], error) {
	if input == nil {
		return response.Response[KeyView]{}, errors.BadRequest("请求格式不正确")
	}
	name, err := cleanName(input.Name)
	if err != nil {
		return response.Response[KeyView]{}, err
	}
	if len(input.PrivateKey) == 0 || len(input.PrivateKey) > 64*1024 || len(input.Passphrase) > 256 {
		return response.Response[KeyView]{}, errors.BadRequest("私钥无法读取，请检查内容和口令")
	}
	privatePEM, public, fingerprint, keyType, err := parsePrivate(input.PrivateKey, input.Passphrase)
	if err != nil {
		return response.Response[KeyView]{}, errors.BadRequest("私钥无法读取，请检查内容和口令")
	}
	sealed, err := seal(r.hub.secret, privatePEM)
	if err != nil {
		return response.Response[KeyView]{}, errors.Internal("保存登录证书失败")
	}
	row := Key{Name: name, Type: keyType, Fingerprint: fingerprint, Public: public, PrivateEnc: sealed, CreatedBy: owner}
	if err := r.hub.repo.SaveKey(&row); err != nil {
		if isDuplicate(err) {
			return response.Response[KeyView]{}, errors.Conflict("已有同名证书")
		}
		return response.Response[KeyView]{}, errors.Unavailable("保存登录证书失败")
	}
	return response.OK(row.View()), nil
}

func (r *Resource) GenerateKey(_ context.Context, owner string, input *KeyInput) (response.Response[KeyView], error) {
	if input == nil {
		input = &KeyInput{}
	}
	name, err := cleanName(input.Name)
	if err != nil {
		return response.Response[KeyView]{}, err
	}
	kind := strings.ToLower(strings.TrimSpace(input.Type))
	if kind == "" {
		kind = "ed25519"
	}
	if kind != "ed25519" && kind != "rsa" {
		return response.Response[KeyView]{}, errors.BadRequest("只支持 Ed25519 和 RSA 证书")
	}
	privatePEM, public, fingerprint, keyType, err := generatePrivate(kind, name)
	if err != nil {
		return response.Response[KeyView]{}, errors.Unavailable("生成登录证书失败")
	}
	sealed, err := seal(r.hub.secret, privatePEM)
	if err != nil {
		return response.Response[KeyView]{}, errors.Internal("保存登录证书失败")
	}
	row := Key{Name: name, Type: keyType, Fingerprint: fingerprint, Public: public, PrivateEnc: sealed, CreatedBy: owner}
	if err := r.hub.repo.SaveKey(&row); err != nil {
		if isDuplicate(err) {
			return response.Response[KeyView]{}, errors.Conflict("已有同名证书")
		}
		return response.Response[KeyView]{}, errors.Unavailable("保存登录证书失败")
	}
	return response.OK(row.View()), nil
}

func (r *Resource) RenameKey(_ context.Context, id uint, input *KeyInput) (response.Response[KeyView], error) {
	if input == nil {
		return response.Response[KeyView]{}, errors.BadRequest("请求格式不正确")
	}
	row, err := r.hub.repo.GetKey(id)
	if err != nil {
		return response.Response[KeyView]{}, mapMissing(err)
	}
	name, err := cleanName(input.Name)
	if err != nil {
		return response.Response[KeyView]{}, err
	}
	row.Name = name
	if err := r.hub.repo.SaveKey(&row); err != nil {
		if isDuplicate(err) {
			return response.Response[KeyView]{}, errors.Conflict("已有同名证书")
		}
		return response.Response[KeyView]{}, errors.Unavailable("保存登录证书失败")
	}
	return response.OK(row.View()), nil
}

func (r *Resource) ExportKey(_ context.Context, id uint, owner string) (response.Response[map[string]string], error) {
	row, err := r.hub.repo.GetKey(id)
	if err != nil {
		return response.Response[map[string]string]{}, mapMissing(err)
	}
	privatePEM, err := open(r.hub.secret, row.PrivateEnc)
	if err != nil || strings.TrimSpace(privatePEM) == "" {
		return response.Response[map[string]string]{}, errors.Unavailable("读取登录证书失败")
	}
	slog.Info("导出远程登录证书", "user", owner, "key", row.ID, "name", row.Name)
	return response.OK(map[string]string{"privateKey": privatePEM}), nil
}

func (r *Resource) DeleteKey(_ context.Context, id uint) (response.Response[map[string]bool], error) {
	if _, err := r.hub.repo.GetKey(id); err != nil {
		return response.Response[map[string]bool]{}, mapMissing(err)
	}
	n, err := r.hub.repo.CountHostsByKey(id)
	if err != nil {
		return response.Response[map[string]bool]{}, errors.Unavailable("删除登录证书失败")
	}
	if n > 0 {
		return response.Response[map[string]bool]{}, errors.Conflict("仍有会话使用这张证书")
	}
	if err := r.hub.repo.DeleteKey(id); err != nil {
		return response.Response[map[string]bool]{}, errors.Unavailable("删除登录证书失败")
	}
	return response.OK(map[string]bool{"deleted": true}), nil
}

func (r *Resource) Connect(_ context.Context, owner string, input *ConnectInput) (response.Response[ConnectResult], error) {
	if !r.hub.opts.Enabled {
		return response.Response[ConnectResult]{}, errors.Forbidden(ErrDisabled.Error())
	}
	if input == nil || input.HostID == 0 {
		return response.Response[ConnectResult]{}, errors.BadRequest("请选择要连接的主机")
	}
	host, err := r.hub.repo.GetHost(input.HostID)
	if err != nil {
		return response.Response[ConnectResult]{}, mapMissing(err)
	}
	auth, err := r.authMethods(host, input.Password)
	if err != nil {
		return response.Response[ConnectResult]{}, err
	}
	outcome, err := dialSSH(host.Username, host.Address, host.Port, auth, host.HostKey, input.AcceptHostKey)
	if needConfirm(err) {
		return response.OK(ConnectResult{
			Status:      "confirm",
			Changed:     outcome.changed,
			Fingerprint: outcome.fingerprint,
			KeyType:     outcome.keyType,
			Name:        host.Name,
			Host:        host.Address,
			Port:        host.Port,
			Username:    host.Username,
			HostID:      host.ID,
		}), nil
	}
	if err != nil {
		return response.Response[ConnectResult]{}, publicDialError(host.Address, err)
	}
	fs, home := openSFTP(outcome.client, host.Address)
	sessionID, ticket, err := r.hub.open(outcome.client, fs, home, host, owner)
	if err != nil {
		return response.Response[ConnectResult]{}, mapHub(err)
	}
	if outcome.fingerprint != "" && outcome.fingerprint != host.HostKey {
		if err := r.hub.repo.UpdateHostKey(host.ID, outcome.keyType, outcome.fingerprint); err != nil {
			slog.Warn("保存主机密钥失败", "host", host.Address, "err", err.Error())
		}
	}
	return response.OK(ConnectResult{
		Status:      "connected",
		Fingerprint: outcome.fingerprint,
		KeyType:     outcome.keyType,
		SessionID:   sessionID,
		Ticket:      ticket,
		Name:        host.Name,
		Host:        host.Address,
		Port:        host.Port,
		Username:    host.Username,
		HostID:      host.ID,
	}), nil
}

func (r *Resource) prepareHost(current Host, input *HostInput, create bool) (Host, error) {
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
		port = 22
	}
	if port < 1 || port > 65535 {
		return Host{}, errors.BadRequest("端口不正确")
	}
	username := strings.TrimSpace(input.Username)
	if username == "" || len(username) > 64 || strings.ContainsAny(username, " \t\r\n") {
		return Host{}, errors.BadRequest("请填写用户名")
	}
	mode := strings.TrimSpace(input.AuthMode)
	if mode != AuthPassword && mode != AuthKey {
		return Host{}, errors.BadRequest("请选择密码或证书登录")
	}
	row := current
	row.Name = name
	row.Address = address
	row.Port = port
	row.Username = username
	row.AuthMode = mode
	if mode == AuthKey {
		if input.KeyID == 0 {
			return Host{}, errors.BadRequest("请选择登录证书")
		}
		if _, err := r.hub.repo.GetKey(input.KeyID); err != nil {
			return Host{}, errors.BadRequest("登录证书不存在")
		}
		row.KeyID = input.KeyID
		row.PasswordEnc = ""
		return row, nil
	}
	row.KeyID = 0
	password := input.Password
	if utf8.RuneCountInString(password) > 256 {
		return Host{}, errors.BadRequest("密码过长")
	}
	if password == "" {
		if create || current.PasswordEnc == "" || current.AuthMode != AuthPassword {
			return Host{}, errors.BadRequest("请输入密码")
		}
		row.PasswordEnc = current.PasswordEnc
		return row, nil
	}
	sealed, err := seal(r.hub.secret, password)
	if err != nil {
		return Host{}, errors.Internal("保存远程会话失败")
	}
	row.PasswordEnc = sealed
	return row, nil
}

func (r *Resource) authMethods(host Host, override string) ([]ssh.AuthMethod, error) {
	if host.AuthMode == AuthKey {
		key, err := r.hub.repo.GetKey(host.KeyID)
		if err != nil {
			return nil, errors.BadRequest("登录证书不存在")
		}
		privatePEM, err := open(r.hub.secret, key.PrivateEnc)
		if err != nil {
			return nil, errors.Unavailable("读取登录证书失败")
		}
		signer, err := signerFromPEM(privatePEM)
		if err != nil {
			return nil, errors.BadRequest("登录证书无法使用")
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	}
	password := override
	if password == "" {
		opened, err := open(r.hub.secret, host.PasswordEnc)
		if err != nil {
			return nil, errors.Unavailable("读取登录密码失败")
		}
		password = opened
	}
	if password == "" {
		return nil, errors.BadRequest("请输入密码")
	}
	return []ssh.AuthMethod{ssh.Password(password)}, nil
}

func (r *Resource) keyName(id uint) string {
	if id == 0 {
		return ""
	}
	key, err := r.hub.repo.GetKey(id)
	if err != nil {
		return ""
	}
	return key.Name
}

func openSFTP(client *ssh.Client, address string) (*sftp.Client, string) {
	fs, err := sftp.NewClient(client, sftp.UseConcurrentWrites(true))
	if err != nil {
		slog.Warn("远程主机未打开 SFTP", "host", address, "err", err.Error())
		return nil, "/"
	}
	home := "/"
	if wd, err := fs.Getwd(); err == nil {
		wd = path.Clean(strings.ReplaceAll(wd, "\\", "/"))
		if strings.HasPrefix(wd, "/") {
			home = wd
		}
	}
	return fs, home
}

func publicDialError(address string, err error) error {
	msg := err.Error()
	if strings.Contains(msg, "unable to authenticate") || strings.Contains(msg, "no supported methods") {
		return errors.BadRequest("登录失败，请检查账号、密码或证书")
	}
	slog.Warn("远程登录失败", "host", address, "err", msg)
	return errors.Unavailable("无法连接这台主机")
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

func isDuplicate(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")
}

func mapMissing(err error) error {
	if err == ErrNotFound {
		return errors.NotFound("记录不存在")
	}
	return errors.Unavailable("读取失败")
}

func mapHub(err error) error {
	switch err {
	case nil:
		return nil
	case ErrDisabled:
		return errors.Forbidden(err.Error())
	case ErrBusy, ErrShellBusy:
		return errors.Conflict(err.Error())
	case ErrNotFound:
		return errors.NotFound("会话不存在或已断开")
	default:
		return errors.Unavailable("打开远程会话失败")
	}
}
