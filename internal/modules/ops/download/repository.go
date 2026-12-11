package download

import (
	"time"

	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) All() ([]Task, error) {
	var items []Task
	err := r.db.Order("id desc").Find(&items).Error
	return items, err
}

func (r *Repository) Create(task *Task) error {
	return r.db.Create(task).Error
}

func (r *Repository) Save(task *Task) error {
	return r.db.Save(task).Error
}

func (r *Repository) Delete(id uint) error {
	return r.db.Delete(&Task{}, id).Error
}

func (r *Repository) UpdateProgress(id uint, done, size int64) error {
	return r.db.Model(&Task{}).Where("id = ?", id).Updates(map[string]any{
		"done":       done,
		"size":       size,
		"updated_at": time.Now(),
	}).Error
}
