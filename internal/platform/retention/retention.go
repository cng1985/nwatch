// Package retention 处理超过保留期的执行记录：删除，或移入存档表。
// 只用 GORM 的通用语句，SQLite、MySQL 和 PostgreSQL 的行为一致。
package retention

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DefaultMaxRows 是一张执行记录表最多留下的行数，避免高频任务把表撑大。
const DefaultMaxRows = 5000

const (
	archiveBatch = 200
	insertBatch  = 50
)

// Policy 是执行记录的保留策略。
type Policy struct {
	// Days 是最长保留天数。小于 1 时不按时间清理。
	Days int
	// Archive 为 true 时把超期记录移入存档表，否则直接删除。
	Archive bool
	// MaxRows 是最多留下的行数，超出的最旧记录按同样方式处理。0 表示不限。
	MaxRows int
}

// Table 描述一张执行记录表 S 和它的存档表 A。两张表的主键列都叫 id，存档沿用原记录的 id。
type Table[S any, A any] struct {
	// TimeColumn 是判断是否超期的时间列。
	TimeColumn string
	// ID 返回记录的主键。
	ID func(*S) uint
	// Archive 把记录转换成存档行。
	Archive func(row S, archivedAt time.Time) A
}

// Sweep 处理超期和超量的记录，返回处理的行数。
func Sweep[S any, A any](db *gorm.DB, t Table[S, A], p Policy, now time.Time) (int64, error) {
	if db == nil {
		return 0, errors.New("retention: 数据库未初始化")
	}
	var conds []string
	var args []any
	if p.Days > 0 {
		conds = append(conds, t.TimeColumn+" < ?")
		args = append(args, now.AddDate(0, 0, -p.Days))
	}
	if p.MaxRows > 0 {
		// 第 MaxRows 新的那一行；比它旧的都超量。
		var ids []uint
		err := db.Model(new(S)).Order("id desc").Offset(p.MaxRows-1).Limit(1).Pluck("id", &ids).Error
		if err != nil {
			return 0, err
		}
		if len(ids) == 1 {
			conds = append(conds, "id < ?")
			args = append(args, ids[0])
		}
	}
	if len(conds) == 0 {
		return 0, nil
	}
	where := conds[0]
	if len(conds) == 2 {
		where = conds[0] + " OR " + conds[1]
	}
	if !p.Archive {
		res := db.Where(where, args...).Delete(new(S))
		return res.RowsAffected, res.Error
	}
	var moved int64
	for {
		var rows []S
		if err := db.Where(where, args...).Order("id").Limit(archiveBatch).Find(&rows).Error; err != nil {
			return moved, err
		}
		if len(rows) == 0 {
			return moved, nil
		}
		if err := move(db, t, rows, now); err != nil {
			return moved, err
		}
		moved += int64(len(rows))
	}
}

// move 在一个事务里把一批记录写进存档表并从原表删除，中途失败时两张表都不变。
func move[S any, A any](db *gorm.DB, t Table[S, A], rows []S, now time.Time) error {
	ids := make([]uint, len(rows))
	archived := make([]A, len(rows))
	for i := range rows {
		ids[i] = t.ID(&rows[i])
		archived[i] = t.Archive(rows[i], now)
	}
	return db.Transaction(func(tx *gorm.DB) error {
		// 同一条记录已在存档表里时跳过，重复执行不会报主键冲突。
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&archived, insertBatch).Error; err != nil {
			return err
		}
		return tx.Where("id IN ?", ids).Delete(new(S)).Error
	})
}
