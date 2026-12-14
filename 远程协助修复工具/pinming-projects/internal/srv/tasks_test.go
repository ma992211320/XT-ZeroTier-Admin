package srv

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

func TestTaskAPIFlow(t *testing.T) {
	h, owner, deputy, member, sh := memberSetup(t)
	defer h.close()
	if _, err := h.st.SetPermsByAccounts([]int{3}, map[string]store.Perm{sh.ID: {Download: true}}, "测试"); err != nil {
		t.Fatal(err)
	}
	p, err := h.st.CreateProject(sh.ID, "示例工程三期", []string{"初审"}, "老板")
	if err != nil {
		t.Fatal(err)
	}
	p2, err := h.st.CreateProject(sh.ID, "保利二期", []string{"初审"}, "老板")
	if err != nil {
		t.Fatal(err)
	}

	// 普通成员不能看名单、不能派工
	if code, _ := h.do(http.MethodGet, "/api/assignees", member, nil); code != http.StatusForbidden {
		t.Fatalf("成员不应拿到派工名单: %d", code)
	}
	steps := proto.TaskStepsReq{Rev: 0, Steps: []proto.TaskStepInput{
		{Name: "看现场", Assignments: []proto.TaskAssignmentInput{{AccountID: 3}}},
		{Name: "出初稿", Assignments: []proto.TaskAssignmentInput{{Role: "土建", AccountID: 3}, {Role: "安装", AccountID: 2}}},
		{Name: "终稿"},
		{Name: "存档"},
	}}
	if code, _ := h.do(http.MethodPut, "/api/projects/"+p.ID+"/steps", member, steps); code != http.StatusForbidden {
		t.Fatalf("成员不能派工: %d", code)
	}

	_, resp := h.do(http.MethodGet, "/api/assignees", deputy, nil)
	var people []proto.Assignee
	h.into(resp, &people)
	if len(people) != 3 {
		t.Fatalf("名单应是 3 个已验证账号（未验证设备不在内）: %+v", people)
	}

	code, resp := h.do(http.MethodPut, "/api/projects/"+p.ID+"/steps", deputy, steps)
	if code != http.StatusOK {
		t.Fatalf("副管理员派工: %d %s", code, resp.Message)
	}
	var tk proto.ProjectTasks
	h.into(resp, &tk)
	if tk.Rev != 1 || len(tk.Steps) != 4 || tk.Steps[0].Assignments[0].AccountName != "张三" {
		t.Fatalf("派工结果不对: %+v", tk)
	}
	// 另一个项目的进度互不影响
	code, _ = h.do(http.MethodPut, "/api/projects/"+p2.ID+"/steps", owner, proto.TaskStepsReq{Steps: []proto.TaskStepInput{
		{Name: "资料扫描", Assignments: []proto.TaskAssignmentInput{{AccountID: 3}}},
	}})
	if code != http.StatusOK {
		t.Fatalf("第二个项目: %d", code)
	}

	// 名单外的人不能派
	bad := proto.TaskStepsReq{Rev: 1, Steps: []proto.TaskStepInput{{Name: "x", Assignments: []proto.TaskAssignmentInput{{AccountID: 99}}}}}
	if code, _ := h.do(http.MethodPut, "/api/projects/"+p.ID+"/steps", owner, bad); code != http.StatusBadRequest {
		t.Fatalf("名单外的人应拒绝: %d", code)
	}
	// 旧 rev 冲突
	if code, _ := h.do(http.MethodPut, "/api/projects/"+p.ID+"/steps", owner, steps); code != http.StatusConflict {
		t.Fatalf("旧 rev 应 409: %d", code)
	}

	// 项目列表带摘要
	_, resp = h.do(http.MethodGet, "/api/projects?shareId="+sh.ID, member, nil)
	var projs []proto.Project
	h.into(resp, &projs)
	found := false
	for _, x := range projs {
		if x.ID == p.ID {
			found = true
			if x.TaskTotal != 4 || x.TaskDone != 0 || x.TaskCurrent != "看现场" || x.TaskState != store.TaskStatePending {
				t.Fatalf("项目摘要不对: %+v", x)
			}
		}
	}
	if !found {
		t.Fatal("项目列表里没有项目")
	}

	// 我的任务
	_, resp = h.do(http.MethodGet, "/api/tasks/mine", member, nil)
	var mine []proto.MyTask
	h.into(resp, &mine)
	if len(mine) != 3 {
		t.Fatalf("张三应有 3 行（两个项目）: %+v", mine)
	}

	aid := tk.Steps[0].Assignments[0].ID
	other := tk.Steps[1].Assignments[1].ID // 副手的行
	statusURL := func(a string) string { return "/api/projects/" + p.ID + "/assignments/" + a + "/status" }
	if code, _ := h.do(http.MethodPost, statusURL(other), member, proto.TaskStatusReq{From: "pending", To: "doing"}); code != http.StatusForbidden {
		t.Fatalf("不能改别人的行: %d", code)
	}
	if code, _ := h.do(http.MethodPost, statusURL(aid), member, proto.TaskStatusReq{From: "pending", To: "doing"}); code != http.StatusOK {
		t.Fatalf("开始: %d", code)
	}
	if code, _ := h.do(http.MethodPost, statusURL(aid), member, proto.TaskStatusReq{From: "pending", To: "doing"}); code != http.StatusConflict {
		t.Fatalf("状态对不上应 409: %d", code)
	}
	code, resp = h.do(http.MethodPost, statusURL(aid), member, proto.TaskStatusReq{From: "doing", To: "done"})
	if code != http.StatusOK {
		t.Fatalf("完成: %d %s", code, resp.Message)
	}
	h.into(resp, &tk)
	if tk.Summary.Done != 1 || tk.Summary.Current != "出初稿" {
		t.Fatalf("完成后摘要不对: %+v", tk.Summary)
	}
	log, _ := os.ReadFile(h.st.ProjectPath(sh, p) + "/" + store.ActivityLogName)
	if !strings.Contains(string(log), "看现场") || !strings.Contains(string(log), "标记完成") {
		t.Fatalf("完成应写操作记录: %s", log)
	}

	// 没有该共享权限的人看不到任务
	if code, _ := h.do(http.MethodGet, "/api/projects/"+p.ID+"/steps", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("无令牌: %d", code)
	}
}

func TestStorageAdminCanEditTasks(t *testing.T) {
	h, _, _, _, sh := memberSetup(t)
	defer h.close()
	p, _ := h.st.CreateProject(sh.ID, "项目一", []string{"初审"}, "老板")
	code, resp := h.do(http.MethodPost, "/api/projects/"+p.ID+"/steps", h.admTok, proto.TaskAddStepReq{
		Rev: 0, Step: proto.TaskStepInput{Name: "看现场", Assignments: []proto.TaskAssignmentInput{{AccountID: 3}}},
	})
	if code != http.StatusOK {
		t.Fatalf("储存端本机应能派工: %d %s", code, resp.Message)
	}
	var tk proto.ProjectTasks
	h.into(resp, &tk)
	aid := tk.Steps[0].Assignments[0].ID
	code, _ = h.do(http.MethodPost, "/api/projects/"+p.ID+"/assignments/"+aid+"/status", h.admTok,
		proto.TaskStatusReq{From: "pending", To: "done"})
	if code != http.StatusOK {
		t.Fatalf("管理员可直接改状态: %d", code)
	}
}
