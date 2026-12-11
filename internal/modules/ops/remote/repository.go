package remote

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

// Repository 保存远程会话和登录证书。
type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) ListHosts(q string) ([]Host, error) {
	tx := r.db.Order("id desc")
	q = strings.ToLower(strings.TrimSpace(q))
	if q != "" {
		like := "%" + q + "%"
		tx = tx.Where("LOWER(name) LIKE ? OR LOWER(address) LIKE ? OR LOWER(username) LIKE ?", like, like, like)
	}
	var rows []Host
	err := tx.Find(&rows).Error
	return rows, err
}

func (r *Repository) HostsByName(name string) ([]Host, error) {
	var rows []Host
	err := r.db.Where("name = ?", name).Find(&rows).Error
	return rows, err
}

func (r *Repository) Transaction(fn func(tx *Repository) error) error {
	return r.db.Transaction(func(db *gorm.DB) error {
		return fn(&Repository{db: db})
	})
}

func (r *Repository) GetHost(id uint) (Host, error) {
	var row Host
	err := r.db.First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Host{}, ErrNotFound
	}
	return row, err
}

func (r *Repository) SaveHost(row *Host) error {
	return r.db.Save(row).Error
}

func (r *Repository) DeleteHost(id uint) error {
	return r.db.Delete(&Host{}, id).Error
}

func (r *Repository) UpdateHostKey(id uint, keyType, fingerprint string) error {
	return r.db.Model(&Host{}).Where("id = ?", id).Updates(map[string]any{
		"host_key":      fingerprint,
		"host_key_type": keyType,
	}).Error
}

func (r *Repository) CountHostsByKey(id uint) (int64, error) {
	var n int64
	err := r.db.Model(&Host{}).Where("key_id = ?", id).Count(&n).Error
	return n, err
}

func (r *Repository) ListKeys(q string) ([]Key, error) {
	tx := r.db.Order("id desc")
	q = strings.ToLower(strings.TrimSpace(q))
	if q != "" {
		like := "%" + q + "%"
		tx = tx.Where("LOWER(name) LIKE ? OR LOWER(fingerprint) LIKE ?", like, like)
	}
	var rows []Key
	err := tx.Find(&rows).Error
	return rows, err
}

func (r *Repository) KeyByName(name string) (Key, error) {
	var row Key
	err := r.db.Where("name = ?", name).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Key{}, ErrNotFound
	}
	return row, err
}

func (r *Repository) GetKey(id uint) (Key, error) {
	var row Key
	err := r.db.First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Key{}, ErrNotFound
	}
	return row, err
}

func (r *Repository) SaveKey(row *Key) error {
	return r.db.Save(row).Error
}

func (r *Repository) DeleteKey(id uint) error {
	return r.db.Delete(&Key{}, id).Error
}

func (r *Repository) KeyNames(ids []uint) (map[uint]string, error) {
	out := map[uint]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []Key
	if err := r.db.Select("id", "name").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row.Name
	}
	return out, nil
}
