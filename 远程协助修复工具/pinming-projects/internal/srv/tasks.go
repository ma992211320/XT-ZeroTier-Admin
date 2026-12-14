package srv

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"pinming-projects/internal/proto"
	"pinming-projects/internal/store"
)

var taskStatusText = map[string]string{
	store.TaskPending: "未开始", store.TaskDoing: "进行中", store.TaskDone: "已完成",
}

func toProtoTasks(projectID string, t *store.ProjectTasks, canEdit bool) proto.ProjectTasks {
	out := proto.ProjectTasks{
		ProjectID: projectID, Rev: t.Rev, Steps: make([]proto.TaskStep, 0, len(t.Steps)),
		CanEdit: canEdit, UpdatedAt: t.UpdatedAt, UpdatedBy: t.UpdatedBy,
	}
	for _, st := range t.Steps {
		state, at := store.StepState(st)
		ps := proto.TaskStep{ID: st.ID, Name: st.Name, Sort: st.Sort, State: state, CompletedAt: at,
			Assignments: make([]proto.TaskAssignment, 0, len(st.Assignments))}
		for _, a := range st.Assignments {
			ps.Assignments = append(ps.Assignments, proto.TaskAssignment{
				ID: a.ID, Role: a.Role, AccountID: a.AccountID, AccountName: a.AccountName,
				Status: a.Status, StartedAt: a.StartedAt, CompletedAt: a.CompletedAt,
			})
		}
		out.Steps = append(out.Steps, ps)
	}
	sum := t.Summary()
	out.Summary = proto.TaskSummary{Done: sum.Done, Total: sum.Total, Current: sum.Current,
		State: sum.State, StartedAt: sum.StartedAt, CompletedAt: sum.CompletedAt}
	return out
}

// assignees 可派工的人：已批准、身份票有效的账号，按账号去重。
func (s *Server) assignees() []proto.Assignee {
	seen := map[int]*proto.Assignee{}
	for _, d := range s.st.ListDevices() {
		if d.Status != proto.DeviceApproved {
			continue
		}
		id := d.VerifiedAccountID()
		if id <= 0 {
			continue
		}
		a := seen[id]
		if a == nil {
			a = &proto.Assignee{AccountID: id, Role: s.roleOf(d)}
			seen[id] = a
		}
		if a.Name == "" && d.AccountName != "" {
			a.Name = d.AccountName
		}
	}
	out := make([]proto.Assignee, 0, len(seen))
	for _, a := range seen {
		if a.Name == "" {
			a.Name = fmt.Sprintf("账号 %d", a.AccountID)
		}
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].AccountID < out[j].AccountID
	})
	return out
}

func (s *Server) handleAssignees(w http.ResponseWriter, _ *http.Request, d *store.Device) {
	if !s.isManager(d) {
		fail(w, http.StatusForbidden, "只有管理员和副管理员可以派工")
		return
	}
	ok(w, s.assignees())
}

func (s *Server) handleGetSteps(w http.ResponseWriter, r *http.Request, d *store.Device) {
	p, _, err := s.requireProject(d, r.PathValue("id"), false)
	if err != nil {
		failErr(w, err)
		return
	}
	t, err := s.st.ProjectTasks(p.ID)
	if err != nil {
		failErr(w, err)
		return
	}
	ok(w, toProtoTasks(p.ID, t, s.isManager(d)))
}

// stepInputs 校验负责人都在可派工名单里，并以储存端记录的姓名为准。
// 原有行没换人的照旧保留，哪怕那人已不在名单里（如设备被吊销）。
func (s *Server) stepInputs(projectID string, in []proto.TaskStepInput) ([]store.StepInput, error) {
	names := map[int]string{}
	for _, a := range s.assignees() {
		names[a.AccountID] = a.Name
	}
	kept := map[string]store.Assignment{}
	if cur, err := s.st.ProjectTasks(projectID); err == nil {
		for _, st := range cur.Steps {
			for _, a := range st.Assignments {
				kept[a.ID] = a
			}
		}
	}
	out := make([]store.StepInput, 0, len(in))
	for _, si := range in {
		st := store.StepInput{ID: si.ID, Name: si.Name}
		for _, ai := range si.Assignments {
			name, ok := names[ai.AccountID]
			if prev, had := kept[ai.ID]; !ok && had && ai.ID != "" && prev.AccountID == ai.AccountID {
				name, ok = prev.AccountName, true
			}
			if ai.AccountID > 0 && !ok {
				return nil, fmt.Errorf("「%s」里选的人不在本储存端的已验证成员中，请刷新名单", strings.TrimSpace(si.Name))
			}
			st.Assignments = append(st.Assignments, store.AssignmentInput{
				ID: ai.ID, Role: ai.Role, AccountID: ai.AccountID, AccountName: name,
			})
		}
		out = append(out, st)
	}
	return out, nil
}

func (s *Server) failTask(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrTaskConflict):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrTaskDenied):
		fail(w, http.StatusForbidden, err.Error())
	default:
		failErr(w, err)
	}
}

func (s *Server) handleSaveSteps(w http.ResponseWriter, r *http.Request, d *store.Device) {
	s.editSteps(w, r, d, false)
}

func (s *Server) handleAddStep(w http.ResponseWriter, r *http.Request, d *store.Device) {
	s.editSteps(w, r, d, true)
}

func (s *Server) editSteps(w http.ResponseWriter, r *http.Request, d *store.Device, add bool) {
	if !s.isManager(d) {
		fail(w, http.StatusForbidden, "只有管理员和副管理员可以创建或修改任务")
		return
	}
	p, _, err := s.requireProject(d, r.PathValue("id"), false)
	if err != nil {
		failErr(w, err)
		return
	}
	by := actorName(d)
	var t *store.ProjectTasks
	action := "task-steps"
	if add {
		var req proto.TaskAddStepReq
		if err := decodeJSON(r, &req); err != nil {
			failErr(w, err)
			return
		}
		in, err := s.stepInputs(p.ID, []proto.TaskStepInput{req.Step})
		if err != nil {
			failErr(w, err)
			return
		}
		t, err = s.st.AddProjectStep(p.ID, req.Rev, in[0], by)
		if err != nil {
			s.failTask(w, err)
			return
		}
		action = "task-step-add"
	} else {
		var req proto.TaskStepsReq
		if err := decodeJSON(r, &req); err != nil {
			failErr(w, err)
			return
		}
		in, err := s.stepInputs(p.ID, req.Steps)
		if err != nil {
			failErr(w, err)
			return
		}
		t, err = s.st.SaveProjectSteps(p.ID, req.Rev, in, by)
		if err != nil {
			s.failTask(w, err)
			return
		}
	}
	sum := t.Summary()
	s.st.Audit(store.AuditEntry{Device: d.ID, Who: by, IP: clientIP(r), Action: action,
		Target: p.Name, Result: fmt.Sprintf("%d/%d", sum.Done, sum.Total)})
	ok(w, toProtoTasks(p.ID, t, true))
}

func (s *Server) handleAssignmentStatus(w http.ResponseWriter, r *http.Request, d *store.Device) {
	p, _, err := s.requireProject(d, r.PathValue("id"), false)
	if err != nil {
		failErr(w, err)
		return
	}
	var req proto.TaskStatusReq
	if err := decodeJSON(r, &req); err != nil {
		failErr(w, err)
		return
	}
	who := activityWho(d)
	ch, err := s.st.SetAssignmentStatus(p.ID, r.PathValue("aid"), req.From, req.To,
		d.VerifiedAccountID(), s.isManager(d), actorName(d))
	if err != nil {
		s.failTask(w, err)
		return
	}
	label := ch.Step.Name
	if ch.Assignment.Role != "" {
		label += "（" + ch.Assignment.Role + "）"
	}
	if req.From != req.To {
		s.st.Audit(store.AuditEntry{Device: d.ID, Who: actorName(d), IP: clientIP(r), Action: "task-status",
			Target: p.Name + "/" + label, Result: taskStatusText[req.From] + "→" + taskStatusText[req.To]})
		if req.To == store.TaskDone {
			action := "标记完成"
			if ch.Assignment.AccountName != "" && ch.Assignment.AccountID != d.VerifiedAccountID() {
				action = "代 " + ch.Assignment.AccountName + " 标记完成"
			}
			if ch.StepDone {
				action += "，该进度已全部完成"
			}
			s.st.AppendProjectActivity(p.ID, store.FormatActivity("任务", label, who, action))
		}
	}
	ok(w, toProtoTasks(p.ID, ch.Tasks, s.isManager(d)))
}

func (s *Server) handleMyTasks(w http.ResponseWriter, _ *http.Request, d *store.Device) {
	acc := d.VerifiedAccountID()
	out := []proto.MyTask{}
	if acc <= 0 {
		ok(w, out)
		return
	}
	visible := func(shareID string) bool { return canRead(d, shareID) || canWrite(d, shareID) }
	for _, t := range s.st.TasksForAccount(acc, visible) {
		out = append(out, proto.MyTask{
			ProjectID: t.ProjectID, ProjectName: t.ProjectName, ShareID: t.ShareID, ShareName: t.ShareName, Type: t.Type,
			StepID: t.StepID, StepName: t.StepName, StepSort: t.StepSort, StepTotal: t.StepTotal,
			AssignmentID: t.AssignmentID, Role: t.Role, Status: t.Status,
			StartedAt: t.StartedAt, CompletedAt: t.CompletedAt,
		})
	}
	ok(w, out)
}
