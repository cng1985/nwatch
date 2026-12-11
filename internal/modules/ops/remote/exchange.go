package remote

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/cng1985/nwatch/internal/platform/response"
)

const hostFileVersion = 1
const maxHostFile = 500

// HostFile 是主机列表的导入导出文件。
type HostFile struct {
	Version int            `json:"version"`
	Hosts   []HostExchange `json:"hosts"`
}

// HostExchange 是一台主机。密码只出现在导出文件里，列表接口不返回。
type HostExchange struct {
	Name        string `json:"name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	AuthMode    string `json:"authMode"`
	Password    string `json:"password,omitempty"`
	KeyName     string `json:"keyName,omitempty"`
	HostKey     string `json:"hostKey,omitempty"`
	HostKeyType string `json:"hostKeyType,omitempty"`
}

// HostImportResult 是一次导入新建和更新的数量。
type HostImportResult struct {
	Created int      `json:"created"`
	Updated int      `json:"updated"`
	Notes   []string `json:"notes,omitempty"`
}

// ExportHosts 导出全部主机。文件包含密码，便于在另一台管理台导入后继续登录。
func (r *Resource) ExportHosts(context.Context) ([]byte, error) {
	rows, err := r.hub.repo.ListHosts("")
	if err != nil {
		return nil, errors.Unavailable("读取远程会话失败")
	}
	ids := make([]uint, 0, len(rows))
	for _, row := range rows {
		if row.KeyID > 0 {
			ids = append(ids, row.KeyID)
		}
	}
	names, err := r.hub.repo.KeyNames(ids)
	if err != nil {
		return nil, errors.Unavailable("读取远程会话失败")
	}
	file := HostFile{Version: hostFileVersion, Hosts: make([]HostExchange, 0, len(rows))}
	for _, row := range rows {
		item := HostExchange{
			Name:        row.Name,
			Host:        row.Address,
			Port:        row.Port,
			Username:    row.Username,
			AuthMode:    row.AuthMode,
			KeyName:     names[row.KeyID],
			HostKey:     row.HostKey,
			HostKeyType: row.HostKeyType,
		}
		if row.AuthMode == AuthPassword && row.PasswordEnc != "" {
			password, err := open(r.hub.secret, row.PasswordEnc)
			if err != nil {
				return nil, errors.Unavailable("读取登录密码失败")
			}
			item.Password = password
		}
		file.Hosts = append(file.Hosts, item)
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return nil, errors.Internal("导出主机列表失败")
	}
	data = append(data, '\n')
	return data, nil
}

// ImportHosts 按名称新建或更新主机，不会删除文件里没有的主机。
func (r *Resource) ImportHosts(_ context.Context, owner string, file *HostFile) (response.Response[HostImportResult], error) {
	if file == nil || file.Version != hostFileVersion || file.Hosts == nil {
		return response.Response[HostImportResult]{}, errors.BadRequest("导入文件不是主机列表")
	}
	if len(file.Hosts) == 0 {
		return response.Response[HostImportResult]{}, errors.BadRequest("文件里没有主机")
	}
	if len(file.Hosts) > maxHostFile {
		return response.Response[HostImportResult]{}, errors.BadRequest("一次最多导入 500 台主机")
	}
	seen := map[string]struct{}{}
	for _, item := range file.Hosts {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			return response.Response[HostImportResult]{}, errors.BadRequest("请填写 1 到 80 个字的名称")
		}
		if _, ok := seen[name]; ok {
			return response.Response[HostImportResult]{}, errors.BadRequest("文件里有重复的主机名称「" + name + "」")
		}
		seen[name] = struct{}{}
	}
	keys, err := r.hub.repo.ListKeys("")
	if err != nil {
		return response.Response[HostImportResult]{}, errors.Unavailable("读取登录证书失败")
	}
	keyIDs := map[string]uint{}
	for _, key := range keys {
		keyIDs[key.Name] = key.ID
	}
	var result HostImportResult
	err = r.hub.repo.Transaction(func(tx *Repository) error {
		for _, item := range file.Hosts {
			created, note, err := r.applyImported(tx, owner, item, keyIDs)
			if err != nil {
				return err
			}
			if created {
				result.Created++
			} else {
				result.Updated++
			}
			if note != "" {
				result.Notes = append(result.Notes, note)
			}
		}
		return nil
	})
	if err != nil {
		if _, ok := err.(*errors.Error); ok {
			return response.Response[HostImportResult]{}, err
		}
		return response.Response[HostImportResult]{}, errors.Unavailable("导入主机列表失败")
	}
	return response.OK(result), nil
}

func (r *Resource) applyImported(tx *Repository, owner string, item HostExchange, keyIDs map[string]uint) (bool, string, error) {
	name, err := cleanName(item.Name)
	if err != nil {
		return false, "", err
	}
	address, err := cleanAddress(item.Host)
	if err != nil {
		return false, "", err
	}
	port := item.Port
	if port == 0 {
		port = 22
	}
	if port < 1 || port > 65535 {
		return false, "", errors.BadRequest(name + " 的端口不正确")
	}
	username := strings.TrimSpace(item.Username)
	if username == "" || len(username) > 64 || strings.ContainsAny(username, " \t\r\n") {
		return false, "", errors.BadRequest(name + " 请填写用户名")
	}
	mode := strings.TrimSpace(item.AuthMode)
	if mode != AuthPassword && mode != AuthKey {
		return false, "", errors.BadRequest(name + " 请选择密码或证书登录")
	}
	matches, err := tx.HostsByName(name)
	if err != nil {
		return false, "", errors.Unavailable("读取远程会话失败")
	}
	if len(matches) > 1 {
		return false, "", errors.BadRequest("已有多条同名会话「" + name + "」，请先改名再导入")
	}
	current := Host{}
	create := len(matches) == 0
	if !create {
		current = matches[0]
	}
	row := current
	row.Name = name
	row.Address = address
	row.Port = port
	row.Username = username
	row.AuthMode = mode
	note := ""
	if mode == AuthKey {
		keyName := strings.TrimSpace(item.KeyName)
		if keyName == "" || utf8.RuneCountInString(keyName) > 80 {
			return false, "", errors.BadRequest(name + " 请填写证书名称")
		}
		row.PasswordEnc = ""
		if id, ok := keyIDs[keyName]; ok {
			row.KeyID = id
		} else {
			row.KeyID = 0
			note = name + " 没有找到证书「" + keyName + "」，导入后需要重新选择"
		}
	} else {
		row.KeyID = 0
		if utf8.RuneCountInString(item.Password) > 256 {
			return false, "", errors.BadRequest(name + " 的密码过长")
		}
		if item.Password == "" {
			if create || current.AuthMode != AuthPassword || current.PasswordEnc == "" {
				row.PasswordEnc = ""
			} else {
				row.PasswordEnc = current.PasswordEnc
			}
		} else {
			sealed, err := seal(r.hub.secret, item.Password)
			if err != nil {
				return false, "", errors.Internal("保存远程会话失败")
			}
			row.PasswordEnc = sealed
		}
	}
	hostKey, hostKeyType := cleanImportedHostKey(item.HostKey, item.HostKeyType)
	if create || row.Address != current.Address || row.Port != current.Port || hostKey != "" {
		row.HostKey = hostKey
		row.HostKeyType = hostKeyType
	} else {
		row.HostKey = current.HostKey
		row.HostKeyType = current.HostKeyType
	}
	if create {
		row.CreatedBy = owner
	} else {
		row.ID = current.ID
		row.CreatedAt = current.CreatedAt
		row.CreatedBy = current.CreatedBy
	}
	if err := tx.SaveHost(&row); err != nil {
		return false, "", errors.Unavailable("保存远程会话失败")
	}
	return create, note, nil
}

func cleanImportedHostKey(fingerprint, keyType string) (string, string) {
	fingerprint = strings.TrimSpace(fingerprint)
	keyType = strings.TrimSpace(keyType)
	if fingerprint == "" {
		return "", ""
	}
	if len(fingerprint) > 128 || len(keyType) > 64 || strings.ContainsAny(fingerprint+keyType, "\r\n") {
		return "", ""
	}
	if !strings.HasPrefix(fingerprint, "SHA256:") {
		return "", ""
	}
	return fingerprint, keyType
}
