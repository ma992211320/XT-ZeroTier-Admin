package store

import (
	"errors"
	"testing"
)

func taskStore(t *testing.T) (*Store, *Project) {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sh, err := s.CreateShare("图纸", []string{"初稿"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateProject(sh.ID, "示例工程三期", []string{"初稿"}, "张三")
	if err != nil {
		t.Fatal(err)
	}
	return s, p
}

func TestTaskStepsAndSummary(t *testing.T) {
	s, p := taskStore(t)
	if sum := s.TaskSummaryOf(p.ID); sum.State != TaskStateNone || sum.Total != 0 {
		t.Fatalf("新项目应没有任务: %+v", sum)
	}
	tk, err := s.SaveProjectSteps(p.ID, 0, []StepInput{
		{Name: "看现场", Assignments: []AssignmentInput{{AccountID: 3, AccountName: "张三"}}},
		{Name: "出初稿", Assignments: []AssignmentInput{
			{Role: "土建", AccountID: 3, AccountName: "张三"},
			{Role: "安装", AccountID: 4, AccountName: "李四"},
		}},
		{Name: "存档"},
	}, "老板")
	if err != nil {
		t.Fatal(err)
	}
	if tk.Rev != 1 || len(tk.Steps) != 3 {
		t.Fatalf("保存结果不对: %+v", tk)
	}
	sum := s.TaskSummaryOf(p.ID)
	if sum.Total != 3 || sum.Done != 0 || sum.Current != "看现场" || sum.State != TaskStatePending {
		t.Fatalf("摘要不对: %+v", sum)
	}
	if _, err := s.SaveProjectSteps(p.ID, 0, nil, "老板"); !errors.Is(err, ErrTaskConflict) {
		t.Fatalf("旧 rev 应冲突: %v", err)
	}

	a0 := tk.Steps[0].Assignments[0]
	if _, err := s.SetAssignmentStatus(p.ID, a0.ID, TaskPending, TaskDone, 3, false, "张三"); err == nil {
		t.Fatal("负责人不能跳过进行中")
	}
	if _, err := s.SetAssignmentStatus(p.ID, a0.ID, TaskPending, TaskDoing, 4, false, "李四"); !errors.Is(err, ErrTaskDenied) {
		t.Fatalf("别人的行不能改: %v", err)
	}
	if _, err := s.SetAssignmentStatus(p.ID, a0.ID, TaskPending, TaskDoing, 3, false, "张三"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetAssignmentStatus(p.ID, a0.ID, TaskPending, TaskDoing, 3, false, "张三"); !errors.Is(err, ErrTaskConflict) {
		t.Fatalf("状态对不上应冲突: %v", err)
	}
	ch, err := s.SetAssignmentStatus(p.ID, a0.ID, TaskDoing, TaskDone, 3, false, "张三")
	if err != nil || !ch.StepDone {
		t.Fatalf("完成第一条: %+v %v", ch, err)
	}
	sum = s.TaskSummaryOf(p.ID)
	if sum.Done != 1 || sum.Current != "出初稿" || sum.State != TaskStateDoing || sum.StartedAt == "" {
		t.Fatalf("完成一条后摘要不对: %+v", sum)
	}

	// 多人分工：一人完成不算整条完成
	rows := ch.Tasks.Steps[1].Assignments
	for _, to := range []string{TaskDoing, TaskDone} {
		from := TaskPending
		if to == TaskDone {
			from = TaskDoing
		}
		ch, err = s.SetAssignmentStatus(p.ID, rows[0].ID, from, to, 3, false, "张三")
		if err != nil {
			t.Fatal(err)
		}
	}
	if ch.StepDone {
		t.Fatal("还有人没完成，整条不应完成")
	}
	// 管理员退回清时间
	ch, err = s.SetAssignmentStatus(p.ID, rows[0].ID, TaskDone, TaskPending, 0, true, "老板")
	if err != nil || ch.Assignment.StartedAt != "" || ch.Assignment.CompletedAt != "" {
		t.Fatalf("退回应清时间: %+v %v", ch, err)
	}

	mine := s.TasksForAccount(3, nil)
	if len(mine) != 2 || mine[0].Status == TaskDone {
		t.Fatalf("我的任务不对: %+v", mine)
	}

	// 换人：负责人变了的行重新开始，其余保持
	cur, _ := s.ProjectTasks(p.ID)
	in := make([]StepInput, 0, len(cur.Steps))
	for _, st := range cur.Steps {
		si := StepInput{ID: st.ID, Name: st.Name}
		for _, a := range st.Assignments {
			ai := AssignmentInput{ID: a.ID, Role: a.Role, AccountID: a.AccountID, AccountName: a.AccountName}
			if st.Sort == 1 {
				ai.AccountID, ai.AccountName = 5, "王五"
			}
			si.Assignments = append(si.Assignments, ai)
		}
		in = append(in, si)
	}
	tk, err = s.SaveProjectSteps(p.ID, cur.Rev, in, "老板")
	if err != nil {
		t.Fatal(err)
	}
	if a := tk.Steps[0].Assignments[0]; a.AccountID != 5 || a.Status != TaskPending {
		t.Fatalf("换人后应重新开始: %+v", a)
	}
	if len(s.TasksForAccount(3, nil)) != 1 || len(s.TasksForAccount(5, nil)) != 1 {
		t.Fatal("换人后我的任务应随之变化")
	}
}

func TestTasksFollowProjectThroughRecycle(t *testing.T) {
	s, p := taskStore(t)
	if _, err := s.SaveProjectSteps(p.ID, 0, []StepInput{{Name: "看现场"}}, "老板"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProject(p.ID, "老板", "d1"); err != nil {
		t.Fatal(err)
	}
	if fileExists(s.taskPath(p.ID)) {
		t.Fatal("删除后任务文件应随项目进回收站")
	}
	items := s.ListRecycle()
	if len(items) != 1 {
		t.Fatalf("回收站应有一条: %+v", items)
	}
	if err := s.RestoreRecycle(items[0].ID); err != nil {
		t.Fatal(err)
	}
	ps := s.ListProjects(p.ShareID)
	if len(ps) != 1 || ps[0].ID == p.ID {
		t.Fatalf("还原后应是新项目 ID: %+v", ps)
	}
	tk, err := s.ProjectTasks(ps[0].ID)
	if err != nil || len(tk.Steps) != 1 || tk.Steps[0].Name != "看现场" {
		t.Fatalf("还原后进度应还在: %+v %v", tk, err)
	}

	if err := s.DeleteProject(ps[0].ID, "老板", "d1"); err != nil {
		t.Fatal(err)
	}
	items = s.ListRecycle()
	if err := s.PurgeRecycleItem(items[0].ID); err != nil {
		t.Fatal(err)
	}
	if fileExists(s.taskPath(ps[0].ID)) {
		t.Fatal("彻底删除后不应留任务文件")
	}
}

func TestTaskStepValidation(t *testing.T) {
	s, p := taskStore(t)
	if _, err := s.SaveProjectSteps(p.ID, 0, []StepInput{{Name: " "}}, "x"); err == nil {
		t.Fatal("空名称应拒绝")
	}
	if _, err := s.SaveProjectSteps(p.ID, 0, []StepInput{{Name: "看现场", Assignments: []AssignmentInput{{Role: "土建"}}}}, "x"); err == nil {
		t.Fatal("没选负责人应拒绝")
	}
	if _, err := s.SaveProjectSteps("nope", 0, nil, "x"); err == nil {
		t.Fatal("不存在的项目应拒绝")
	}
}
