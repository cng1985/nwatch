package retention_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/cng1985/nwatch/internal/platform/config"
	"github.com/cng1985/nwatch/internal/platform/database"
	"github.com/cng1985/nwatch/internal/platform/database/dbtest"
	"github.com/cng1985/nwatch/internal/platform/retention"
	"gorm.io/gorm"
)

type Run struct {
	ID        uint      `gorm:"primaryKey"`
	Name      string    `gorm:"size:64"`
	Output    string    `gorm:"type:text"`
	Trigger   string    `gorm:"size:16"`
	StartedAt time.Time `gorm:"index"`
}

func (Run) TableName() string { return "retention_runs" }

type RunArchive struct {
	Run
	ArchivedAt time.Time `gorm:"index"`
}

func (RunArchive) TableName() string { return "retention_runs_archive" }

var runTable = retention.Table[Run, RunArchive]{
	TimeColumn: "started_at",
	ID:         func(r *Run) uint { return r.ID },
	Archive:    func(r Run, at time.Time) RunArchive { return RunArchive{Run: r, ArchivedAt: at} },
}

func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	cfg := config.Default()
	dbtest.Configure(t, cfg)
	db, err := database.Open(database.OptionsFromConfig(cfg))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	if err := db.AutoMigrate(&Run{}, &RunArchive{}); err != nil {
		t.Fatal(err)
	}
	return db
}

// seed 写入 n 条记录，第 i 条（从 0 起）开始于 now 之前 ages[i] 天。
func seed(t *testing.T, db *gorm.DB, now time.Time, ages ...int) []Run {
	t.Helper()
	rows := make([]Run, len(ages))
	for i, age := range ages {
		rows[i] = Run{
			Name:      fmt.Sprintf("任务-%d", i),
			Output:    fmt.Sprintf("输出 %d\nline2", i),
			Trigger:   "schedule",
			StartedAt: now.AddDate(0, 0, -age).Add(-time.Minute),
		}
	}
	if err := db.CreateInBatches(&rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func ids(t *testing.T, db *gorm.DB, model any) []uint {
	t.Helper()
	var out []uint
	if err := db.Model(model).Order("id").Pluck("id", &out).Error; err != nil {
		t.Fatal(err)
	}
	return out
}

func sameIDs(got []uint, want ...uint) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestSweepDeletesExpired(t *testing.T) {
	db := openDB(t)
	now := time.Now()
	rows := seed(t, db, now, 10, 6, 5, 4, 0)

	n, err := retention.Sweep(db, runTable, retention.Policy{Days: 5}, now)
	if err != nil || n != 3 {
		t.Fatalf("swept %d, %v", n, err)
	}
	if got := ids(t, db, &Run{}); !sameIDs(got, rows[3].ID, rows[4].ID) {
		t.Fatalf("kept %v", got)
	}
	if got := ids(t, db, &RunArchive{}); len(got) != 0 {
		t.Fatalf("delete mode archived %v", got)
	}
}

func TestSweepArchivesExpired(t *testing.T) {
	db := openDB(t)
	now := time.Now()
	rows := seed(t, db, now, 10, 6, 4, 0)

	n, err := retention.Sweep(db, runTable, retention.Policy{Days: 5, Archive: true}, now)
	if err != nil || n != 2 {
		t.Fatalf("swept %d, %v", n, err)
	}
	if got := ids(t, db, &Run{}); !sameIDs(got, rows[2].ID, rows[3].ID) {
		t.Fatalf("kept %v", got)
	}
	var archived []RunArchive
	if err := db.Order("id").Find(&archived).Error; err != nil {
		t.Fatal(err)
	}
	if len(archived) != 2 {
		t.Fatalf("archived %d", len(archived))
	}
	for i, a := range archived {
		src := rows[i]
		if a.ID != src.ID || a.Name != src.Name || a.Output != src.Output || a.Trigger != src.Trigger ||
			a.StartedAt.Sub(src.StartedAt).Abs() > time.Second || a.ArchivedAt.Sub(now).Abs() > time.Second {
			t.Fatalf("archive %d = %+v, source %+v", i, a, src)
		}
	}

	// 没有新的超期记录时再跑一次，两张表都不变。
	n, err = retention.Sweep(db, runTable, retention.Policy{Days: 5, Archive: true}, now)
	if err != nil || n != 0 {
		t.Fatalf("second sweep %d, %v", n, err)
	}
	if got := ids(t, db, &RunArchive{}); !sameIDs(got, rows[0].ID, rows[1].ID) {
		t.Fatalf("archive after second sweep %v", got)
	}
}

// 存档表里已经有同编号的行时不报错，原表里的那一行照常移走。
func TestSweepArchiveSkipsExisting(t *testing.T) {
	db := openDB(t)
	now := time.Now()
	rows := seed(t, db, now, 9, 8)
	earlier := now.Add(-time.Hour)
	if err := db.Create(&RunArchive{Run: rows[0], ArchivedAt: earlier}).Error; err != nil {
		t.Fatal(err)
	}

	n, err := retention.Sweep(db, runTable, retention.Policy{Days: 5, Archive: true}, now)
	if err != nil || n != 2 {
		t.Fatalf("swept %d, %v", n, err)
	}
	if got := ids(t, db, &Run{}); len(got) != 0 {
		t.Fatalf("kept %v", got)
	}
	var first RunArchive
	if err := db.First(&first, rows[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if first.ArchivedAt.Sub(earlier).Abs() > time.Second {
		t.Fatalf("existing archive row was overwritten: %v", first.ArchivedAt)
	}
	if got := ids(t, db, &RunArchive{}); !sameIDs(got, rows[0].ID, rows[1].ID) {
		t.Fatalf("archive %v", got)
	}
}

// 写存档表失败时返回错误，原表里的记录一条都不少。
func TestSweepArchiveFailureKeepsSource(t *testing.T) {
	db := openDB(t)
	now := time.Now()
	rows := seed(t, db, now, 9, 8, 0)
	if err := db.Migrator().DropTable(&RunArchive{}); err != nil {
		t.Fatal(err)
	}

	if _, err := retention.Sweep(db, runTable, retention.Policy{Days: 5, Archive: true}, now); err == nil {
		t.Fatal("expected an error when the archive table is missing")
	}
	if got := ids(t, db, &Run{}); !sameIDs(got, rows[0].ID, rows[1].ID, rows[2].ID) {
		t.Fatalf("source rows after failed archive %v", got)
	}
}

// 超过一批的数量时分批移完。
func TestSweepArchivesInBatches(t *testing.T) {
	db := openDB(t)
	now := time.Now()
	ages := make([]int, 450)
	for i := range ages {
		ages[i] = 30
	}
	ages = append(ages, 1, 0)
	rows := seed(t, db, now, ages...)

	n, err := retention.Sweep(db, runTable, retention.Policy{Days: 5, Archive: true}, now)
	if err != nil || n != 450 {
		t.Fatalf("swept %d, %v", n, err)
	}
	if got := ids(t, db, &Run{}); !sameIDs(got, rows[450].ID, rows[451].ID) {
		t.Fatalf("kept %v", got)
	}
	var count int64
	if err := db.Model(&RunArchive{}).Count(&count).Error; err != nil || count != 450 {
		t.Fatalf("archived %d, %v", count, err)
	}
}

// 行数超过上限时，最旧的记录即使没有超期也按同样方式处理。
func TestSweepMaxRows(t *testing.T) {
	for _, archive := range []bool{false, true} {
		t.Run(fmt.Sprintf("archive=%v", archive), func(t *testing.T) {
			db := openDB(t)
			now := time.Now()
			rows := seed(t, db, now, 9, 1, 1, 0, 0, 0)

			n, err := retention.Sweep(db, runTable, retention.Policy{Days: 5, Archive: archive, MaxRows: 3}, now)
			if err != nil || n != 3 {
				t.Fatalf("swept %d, %v", n, err)
			}
			if got := ids(t, db, &Run{}); !sameIDs(got, rows[3].ID, rows[4].ID, rows[5].ID) {
				t.Fatalf("kept %v", got)
			}
			got := ids(t, db, &RunArchive{})
			if archive && !sameIDs(got, rows[0].ID, rows[1].ID, rows[2].ID) {
				t.Fatalf("archived %v", got)
			}
			if !archive && len(got) != 0 {
				t.Fatalf("delete mode archived %v", got)
			}
		})
	}
}

func TestSweepWithoutLimitsKeepsEverything(t *testing.T) {
	db := openDB(t)
	now := time.Now()
	seed(t, db, now, 400, 30, 0)

	n, err := retention.Sweep(db, runTable, retention.Policy{}, now)
	if err != nil || n != 0 {
		t.Fatalf("swept %d, %v", n, err)
	}
	if got := ids(t, db, &Run{}); len(got) != 3 {
		t.Fatalf("kept %v", got)
	}
}
