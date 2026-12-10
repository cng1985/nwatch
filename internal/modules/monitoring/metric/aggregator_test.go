package metric_test

import (
	"testing"
	"time"

	"github.com/cng1985/nwatch/internal/modules/monitoring/metric"
	"github.com/cng1985/nwatch/internal/modules/monitoring/shared"
	"github.com/cng1985/nwatch/tests/harness"
)

// 同一个时间桶重复写入时累加，平均值向下取整，耗时为 0 的结果不参与最小值。
func TestRecordAccumulatesBucket(t *testing.T) {
	db := harness.OpenDB(t, harness.NewConfig(t))
	agg := metric.NewAggregator()
	at := time.Date(2026, 3, 4, 10, 20, 30, 0, time.UTC)
	samples := []struct {
		success bool
		ms      int
	}{{true, 100}, {false, 250}, {true, 0}, {true, 52}}
	for _, s := range samples {
		if err := agg.Record(db, 7, at, s.success, s.ms, time.UTC); err != nil {
			t.Fatal(err)
		}
	}
	if err := agg.Record(db, 7, at.Add(time.Minute), true, 40, time.UTC); err != nil {
		t.Fatal(err)
	}

	var rows []shared.MonitorMetric
	if err := db.Where("monitor_id = ?", 7).Order("bucket_type, bucket_time").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want day + hour + 2 minutes", len(rows))
	}
	var minute shared.MonitorMetric
	if err := db.Where("monitor_id = ? AND bucket_type = ? AND bucket_time = ?", 7, shared.BucketMinute,
		time.Date(2026, 3, 4, 10, 20, 0, 0, time.UTC)).First(&minute).Error; err != nil {
		t.Fatal(err)
	}
	// 402 / 4 = 100.5，向下取整是 100，四舍五入会得到 101。
	if minute.Total != 4 || minute.Success != 3 || minute.Failure != 1 ||
		minute.SumResponseTime != 402 || minute.AvgResponseTime != 100 ||
		minute.MaxResponseTime != 250 || minute.MinResponseTime != 52 {
		t.Fatalf("minute bucket %+v", minute)
	}
	var hour shared.MonitorMetric
	if err := db.Where("monitor_id = ? AND bucket_type = ?", 7, shared.BucketHour).First(&hour).Error; err != nil {
		t.Fatal(err)
	}
	// 442 / 5 = 88.4
	if hour.Total != 5 || hour.Success != 4 || hour.SumResponseTime != 442 || hour.AvgResponseTime != 88 ||
		hour.MaxResponseTime != 250 || hour.MinResponseTime != 40 {
		t.Fatalf("hour bucket %+v", hour)
	}
}
