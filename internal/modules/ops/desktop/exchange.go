package desktop

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"strings"
	"unicode/utf8"

	"github.com/cng1985/nwatch/internal/platform/errors"
	"github.com/cng1985/nwatch/internal/platform/response"
)

const hostFileVersion = 1
const maxHostFile = 500

// ExportHosts 导出全部主机。文件包含密码，便于在另一台管理台导入后继续登录。
func (r *Resource) ExportHosts(context.Context) ([]byte, error) {
	rows, err := r.hub.repo.ListHosts("")
	if err != nil {
		return nil, errors.Unavailable("读取远程桌面失败")
	}
	file := HostFile{Version: hostFileVersion, Hosts: make([]HostExchange, 0, len(rows))}
	for _, row := range rows {
		item := HostExchange{
			Name:     row.Name,
			Host:     row.Address,
			Port:     row.Port,
			Username: row.Username,
			Domain:   row.Domain,
		}
		if row.PasswordEnc != "" {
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
	return append(data, '\n'), nil
}

// ImportHosts 按名称新建或更新主机，不会删除文件里没有的主机。
func (r *Resource) ImportHosts(_ context.Context, owner string, file *HostFile) (response.Response[HostImportResponse], error) {
	if file == nil || file.Version != hostFileVersion || file.Hosts == nil {
		return response.Response[HostImportResponse]{}, errors.BadRequest("导入文件不是主机列表")
	}
	if len(file.Hosts) == 0 {
		return response.Response[HostImportResponse]{}, errors.BadRequest("文件里没有主机")
	}
	if len(file.Hosts) > maxHostFile {
		return response.Response[HostImportResponse]{}, errors.BadRequest("一次最多导入 500 台主机")
	}
	seen := map[string]struct{}{}
	for _, item := range file.Hosts {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			return response.Response[HostImportResponse]{}, errors.BadRequest("请填写 1 到 80 个字的名称")
		}
		if _, ok := seen[name]; ok {
			return response.Response[HostImportResponse]{}, errors.BadRequest("文件里有重复的主机名称「" + name + "」")
		}
		seen[name] = struct{}{}
	}
	var result HostImportResponse
	err := r.hub.repo.Transaction(func(tx *Repository) error {
		for _, item := range file.Hosts {
			created, note, err := r.applyImported(tx, owner, item)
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
		var app *errors.Error
		if stdAs(err, &app) {
			return response.Response[HostImportResponse]{}, err
		}
		return response.Response[HostImportResponse]{}, errors.Unavailable("导入主机列表失败")
	}
	return response.OK(result), nil
}

func (r *Resource) applyImported(tx *Repository, owner string, item HostExchange) (bool, string, error) {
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
		port = 3389
	}
	if port < 1 || port > 65535 {
		return false, "", errors.BadRequest(name + " 的端口不正确")
	}
	username := strings.TrimSpace(item.Username)
	if username == "" || len(username) > 64 || strings.ContainsAny(username, " \t\r\n") {
		return false, "", errors.BadRequest(name + " 请填写用户名")
	}
	domain, err := cleanDomain(item.Domain)
	if err != nil {
		return false, "", errors.BadRequest(name + " 的域名不正确")
	}
	if utf8.RuneCountInString(item.Password) > 256 {
		return false, "", errors.BadRequest(name + " 的密码过长")
	}
	matches, err := tx.HostsByName(name)
	if err != nil {
		return false, "", errors.Unavailable("读取远程桌面失败")
	}
	if len(matches) > 1 {
		return false, "", errors.BadRequest("已有多条同名主机「" + name + "」，请先改名再导入")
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
	row.Domain = domain
	note := ""
	if item.Password == "" {
		if create || current.PasswordEnc == "" {
			row.PasswordEnc = ""
			note = name + " 没有密码，导入后需要重新填写"
		} else {
			row.PasswordEnc = current.PasswordEnc
		}
	} else {
		sealed, err := seal(r.hub.secret, item.Password)
		if err != nil {
			return false, "", errors.Internal("保存远程桌面失败")
		}
		row.PasswordEnc = sealed
	}
	if create {
		row.CreatedBy = owner
	} else {
		row.ID = current.ID
		row.CreatedAt = current.CreatedAt
		row.CreatedBy = current.CreatedBy
		if row.Address != current.Address || row.Port != current.Port || row.Username != current.Username || row.Domain != current.Domain || row.PasswordEnc != current.PasswordEnc {
			r.hub.DropHost(current.ID)
		}
	}
	if err := tx.SaveHost(&row); err != nil {
		return false, "", errors.Unavailable("保存远程桌面失败")
	}
	return create, note, nil
}

func stdAs(err error, target **errors.Error) bool {
	return stderrors.As(err, target)
}
