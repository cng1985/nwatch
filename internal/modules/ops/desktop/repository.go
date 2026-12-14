package desktop

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

// Repository 保存 Windows 远程桌面主机。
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
		tx = tx.Where("LOWER(name) LIKE ? OR LOWER(address) LIKE ? OR LOWER(username) LIKE ? OR LOWER(domain) LIKE ?", like, like, like, like)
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
