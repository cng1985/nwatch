package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cng1985/nwatch/internal/modules/jobs/cronjob"
	"github.com/cng1985/nwatch/internal/modules/monitoring/maintenance"
	"github.com/cng1985/nwatch/internal/modules/monitoring/shared"
)

type settingsView struct {
	Timezone                string `json:"timezone"`
	CheckRetentionDays      int    `json:"checkRetentionDays"`
	EventRetentionDays      int    `json:"eventRetentionDays"`
	MetricRetentionDays     int    `json:"metricRetentionDays"`
	HourMetricRetentionDays int    `json:"hourMetricRetentionDays"`
	RunRetentionDays        int    `json:"runRetentionDays"`
	RunExpireAction         string `json:"runExpireAction"`
	DefaultTimeout          int    `json:"defaultTimeout"`
	DefaultInterval         int    `json:"defaultInterval"`
}

func readSettings(t *testing.T, rec *httptest.ResponseRecorder) settingsView {
	t.Helper()
	assertCode(t, rec, 200)
	var body struct {
		Data settingsView `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data
}

// setRunRetention 通过系统配置接口修改执行记录的保留策略。
func setRunRetention(t *testing.T, s *testServer, token string, days int, action string) {
	t.Helper()
	view := readSettings(t, do(t, s, http.MethodGet, "/api/settings", token, nil))
	view.RunRetentionDays = days
	view.RunExpireAction = action
	got := readSettings(t, do(t, s, http.MethodPut, "/api/settings", token, view))
	if got.RunRetentionDays != days || got.RunExpireAction != action {
		t.Fatalf("settings after update %+v", got)
	}
}

func TestRunRetentionSettings(t *testing.T) {
	s := newTestServer(t)
	token := login(t, s)

	view := readSettings(t, do(t, s, http.MethodGet, "/api/settings", token, nil))
	if view.RunRetentionDays != 5 || view.RunExpireAction != "delete" {
		t.Fatalf("defaults %+v", view)
	}

	setRunRetention(t, s, token, 12, "archive")
	policy := s.store.RunRetention()
	if policy.Days != 12 || !policy.Archive || policy.MaxRows != 5000 {
		t.Fatalf("policy %+v", policy)
	}

	// 旧客户端不带这两个字段时，其余配置照常保存，保留策略不变。
	legacy := map[string]any{
		"timezone": "Asia/Shanghai", "checkRetentionDays": 9, "eventRetentionDays": 365,
		"metricRetentionDays": 90, "hourMetricRetentionDays": 730, "defaultTimeout": 5, "defaultInterval": 60,
	}
	view = readSettings(t, do(t, s, http.MethodPut, "/api/settings", token, legacy))
	if view.CheckRetentionDays != 9 || view.RunRetentionDays != 12 || view.RunExpireAction != "archive" {
		t.Fatalf("legacy update %+v", view)
	}

	for name, patch := range map[string]map[string]any{
		"unknown action": {"runExpireAction": "move"},
		"negative days":  {"runRetentionDays": -1},
		"too many days":  {"runRetentionDays": 3651},
	} {
		body := map[string]any{}
		for k, v := range legacy {
			body[k] = v
		}
		for k, v := range patch {
			body[k] = v
		}
		rec := do(t, s, http.MethodPut, "/api/settings", token, body)
		if rec.Code != 200 || !jsonContains(rec.Body.String(), `"code":400`) {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	view = readSettings(t, do(t, s, http.MethodGet, "/api/settings", token, nil))
	if view.RunRetentionDays != 12 || view.RunExpireAction != "archive" {
		t.Fatalf("after rejected updates %+v", view)
	}
}

// seedRuns 各写入一条 9 天前和一条 1 天前的定时任务、脚本执行记录。
func seedRuns(t *testing.T, s *testServer) (oldCron, newCron cronjob.CronRun, oldScript, newScript shared.ScriptRun) {
	t.Helper()
	now := time.Now()
	at := func(days int) time.Time { return now.AddDate(0, 0, -days) }
	monitorID := uint(77)
	oldCron = cronjob.CronRun{
		JobID: 3, Name: "旧任务", Cron: "0 2 * * *", Command: "echo old", WorkDir: "/tmp", ExitCode: 2,
		Stdout: "old-out", Stderr: "old-err", ErrorMessage: "退出码 2", DurationMs: 15,
		Trigger: cronjob.CronTriggerSchedule, StartedAt: at(9), FinishedAt: at(9).Add(time.Second),
	}
	newCron = cronjob.CronRun{
		JobID: 3, Name: "新任务", Cron: "0 2 * * *", Command: "echo new", Success: true,
		Stdout: "new-out", Trigger: cronjob.CronTriggerManual, StartedAt: at(1), FinishedAt: at(1),
	}
	oldScript = shared.ScriptRun{
		MonitorID: &monitorID, Name: "旧脚本", Command: "echo old", WorkDir: "/tmp", ExitCode: 1,
		Stdout: "old-script-out", Stderr: "old-script-err", ErrorMessage: "失败", DurationMs: 8,
		StartedAt: at(9), FinishedAt: at(9).Add(time.Second),
	}
	newScript = shared.ScriptRun{
		Name: "新脚本", Command: "echo new", Success: true, Stdout: "new-script-out",
		StartedAt: at(1), FinishedAt: at(1),
	}
	for _, row := range []any{&oldCron, &newCron, &oldScript, &newScript} {
		if err := s.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return
}

func cronRunIDs(t *testing.T, s *testServer, model any) []uint {
	t.Helper()
	var ids []uint
	if err := s.db.Model(model).Order("id").Pluck("id", &ids).Error; err != nil {
		t.Fatal(err)
	}
	return ids
}

func onlyID(ids []uint, want uint) bool { return len(ids) == 1 && ids[0] == want }

// 默认策略：超过 5 天的执行记录由每小时的维护任务删除，不写存档表。
func TestRunRetentionDeletesByDefault(t *testing.T) {
	s := newTestServer(t)
	_, newCron, _, newScript := seedRuns(t, s)

	maintenance.New(s.db, s.cfg, s.store, nil).RunOnce()

	if got := cronRunIDs(t, s, &cronjob.CronRun{}); !onlyID(got, newCron.ID) {
		t.Fatalf("cron runs %v", got)
	}
	if got := cronRunIDs(t, s, &shared.ScriptRun{}); !onlyID(got, newScript.ID) {
		t.Fatalf("script runs %v", got)
	}
	if got := cronRunIDs(t, s, &cronjob.CronRunArchive{}); len(got) != 0 {
		t.Fatalf("cron archive %v", got)
	}
	if got := cronRunIDs(t, s, &shared.ScriptRunArchive{}); len(got) != 0 {
		t.Fatalf("script archive %v", got)
	}
}

// 存档策略：超期记录原样移入存档表，查询接口只返回还在保留期内的记录。
func TestRunRetentionArchives(t *testing.T) {
	s := newTestServer(t)
	token := login(t, s)
	setRunRetention(t, s, token, 5, "archive")
	oldCron, newCron, oldScript, newScript := seedRuns(t, s)

	maintenance.New(s.db, s.cfg, s.store, nil).RunOnce()

	if got := cronRunIDs(t, s, &cronjob.CronRun{}); !onlyID(got, newCron.ID) {
		t.Fatalf("cron runs %v", got)
	}
	if got := cronRunIDs(t, s, &shared.ScriptRun{}); !onlyID(got, newScript.ID) {
		t.Fatalf("script runs %v", got)
	}

	var cronArchive []cronjob.CronRunArchive
	if err := s.db.Find(&cronArchive).Error; err != nil || len(cronArchive) != 1 {
		t.Fatalf("cron archive %v %v", cronArchive, err)
	}
	c := cronArchive[0]
	if c.ID != oldCron.ID || c.JobID != 3 || c.Name != "旧任务" || c.Cron != "0 2 * * *" || c.Command != "echo old" ||
		c.WorkDir != "/tmp" || c.ExitCode != 2 || c.Success || c.Stdout != "old-out" || c.Stderr != "old-err" ||
		c.ErrorMessage != "退出码 2" || c.DurationMs != 15 || c.Trigger != cronjob.CronTriggerSchedule ||
		c.StartedAt.Sub(oldCron.StartedAt).Abs() > time.Second || c.FinishedAt.Sub(oldCron.FinishedAt).Abs() > time.Second ||
		time.Since(c.ArchivedAt).Abs() > time.Minute {
		t.Fatalf("cron archive row %+v", c)
	}

	var scriptArchive []shared.ScriptRunArchive
	if err := s.db.Find(&scriptArchive).Error; err != nil || len(scriptArchive) != 1 {
		t.Fatalf("script archive %v %v", scriptArchive, err)
	}
	sc := scriptArchive[0]
	if sc.ID != oldScript.ID || sc.MonitorID == nil || *sc.MonitorID != 77 || sc.Name != "旧脚本" || sc.Command != "echo old" ||
		sc.WorkDir != "/tmp" || sc.ExitCode != 1 || sc.Success || sc.Stdout != "old-script-out" || sc.Stderr != "old-script-err" ||
		sc.ErrorMessage != "失败" || sc.DurationMs != 8 ||
		sc.StartedAt.Sub(oldScript.StartedAt).Abs() > time.Second || time.Since(sc.ArchivedAt).Abs() > time.Minute {
		t.Fatalf("script archive row %+v", sc)
	}

	page := getRuns(t, s, token, "/api/cron-runs")
	if page.Total != 1 || page.Items[0].Name != "新任务" {
		t.Fatalf("cron run list %+v", page)
	}
	rec := do(t, s, http.MethodGet, "/api/scripts/runs", token, nil)
	if rec.Code != 200 || !jsonContains(rec.Body.String(), "新脚本") || jsonContains(rec.Body.String(), "旧脚本") {
		t.Fatalf("script run list %s", rec.Body.String())
	}
}

// 不等每小时的维护任务：任务和脚本每执行一次，也会顺带处理超期记录。
func TestRunRetentionAppliesAfterEachRun(t *testing.T) {
	s := newTestServer(t)
	token := login(t, s)
	setRunRetention(t, s, token, 5, "archive")
	oldCron, _, oldScript, _ := seedRuns(t, s)

	createCronRun(t, s, token, "触发清理", "echo sweep")
	if got := cronRunIDs(t, s, &cronjob.CronRunArchive{}); !onlyID(got, oldCron.ID) {
		t.Fatalf("cron archive after a job run %v", got)
	}
	if got := cronRunIDs(t, s, &cronjob.CronRun{}); len(got) != 2 {
		t.Fatalf("cron runs after a job run %v", got)
	}

	rec := do(t, s, http.MethodPost, "/api/scripts/run", token, map[string]any{"name": "探测", "command": "echo sweep", "timeout": 5})
	assertCode(t, rec, 200)
	if got := cronRunIDs(t, s, &shared.ScriptRunArchive{}); !onlyID(got, oldScript.ID) {
		t.Fatalf("script archive after a script run %v", got)
	}
	if got := cronRunIDs(t, s, &shared.ScriptRun{}); len(got) != 2 {
		t.Fatalf("script runs after a script run %v", got)
	}

	// 改回删除并把保留期缩短到 1 天：1 天前的记录被删除，存档表里已有的记录不动。
	setRunRetention(t, s, token, 1, "delete")
	maintenance.New(s.db, s.cfg, s.store, nil).RunOnce()
	if got := cronRunIDs(t, s, &cronjob.CronRunArchive{}); !onlyID(got, oldCron.ID) {
		t.Fatalf("cron archive after switching to delete %v", got)
	}
	if got := cronRunIDs(t, s, &cronjob.CronRun{}); len(got) != 1 {
		t.Fatalf("cron runs after switching to delete %v", got)
	}
}
