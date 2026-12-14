package store

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
)

// 项目任务：每个项目在 meta.db 里一份。进度名称、分工都由管理员当场输入。
// 每次写入 rev 加一，编辑类请求必须带上读到的 rev，对不上就拒绝，防止两人同时改互相覆盖。

const (
	TasksDir     = "任务"
	taskRecycled = "task.json" // 项目进回收站时任务文件的存放名

	TaskPending = "pending"
	TaskDoing   = "doing"
	TaskDone    = "done"

	// 进度条与项目的汇总状态。
	TaskStateNone       = "none"       // 还没排任务
	TaskStateUnassigned = "unassigned" // 进度没有负责人
	TaskStatePending    = "pending"
	TaskStateDoing      = "doing"
	TaskStateDone       = "done"

	maxSteps             = 50
	maxAssignees         = 20
	maxStepNameRunes     = 40
	maxRoleNameRunes     = 20
	maxAssigneeNameRunes = 32
)

var (
	// ErrTaskConflict 别人已改过任务。
	ErrTaskConflict = errors.New("任务已被别人修改，请刷新后再试")
	// ErrTaskDenied 只能改派给自己的行，且只能往前走。
	ErrTaskDenied = errors.New("只能处理派给自己的任务")
)

// Assignment 进度里的一行分工。
type Assignment struct {
	ID          string `json:"id"`
	Role        string `json:"role"`
	AccountID   int    `json:"accountId"`
	AccountName string `json:"accountName"`
	Status      string `json:"status"`
	StartedAt   string `json:"startedAt,omitempty"`
	CompletedAt string `json:"completedAt,omitempty"`
}

// Step 一条进度，如「看现场」「出初稿」。
type Step struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Sort        int          `json:"sort"`
	Assignments []Assignment `json:"assignments"`
}

// ProjectTasks 一个项目的全部进度。
type ProjectTasks struct {
	Rev       int    `json:"rev"`
	Steps     []Step `json:"steps"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	UpdatedBy string `json:"updatedBy,omitempty"`
}

// StepInput 编辑进度时提交的一条。ID 为空表示新建。
type StepInput struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Assignments []AssignmentInput `json:"assignments"`
}

// AssignmentInput 编辑时提交的一行分工。ID 为空表示新加的人。
type AssignmentInput struct {
	ID          string `json:"id"`
	Role        string `json:"role"`
	AccountID   int    `json:"accountId"`
	AccountName string `json:"accountName"`
}

// TaskSummary 项目列表上显示的摘要，如「1/4 · 出初稿」。
type TaskSummary struct {
	Done        int    `json:"done"`
	Total       int    `json:"total"`
	Current     string `json:"current"`
	State       string `json:"state"`
	StartedAt   string `json:"startedAt,omitempty"`
	CompletedAt string `json:"completedAt,omitempty"`
}

// StepState 单条进度的状态：没有负责人为未分配；全部未开始为未开始；全部完成为已完成；其余为进行中。
func StepState(st Step) (state, completedAt string) {
	if len(st.Assignments) == 0 {
		return TaskStateUnassigned, ""
	}
	pending, done := 0, 0
	for _, a := range st.Assignments {
		switch a.Status {
		case TaskDone:
			done++
			if a.CompletedAt > completedAt {
				completedAt = a.CompletedAt
			}
		case TaskDoing:
		default:
			pending++
		}
	}
	switch {
	case done == len(st.Assignments):
		return TaskStateDone, completedAt
	case pending == len(st.Assignments):
		return TaskStatePending, ""
	default:
		return TaskStateDoing, ""
	}
}

// Summary 汇总：完成条数、当前进度（第一条未全部完成的）、最早开始时间。
func (t *ProjectTasks) Summary() TaskSummary {
	out := TaskSummary{State: TaskStateNone}
	if t == nil || len(t.Steps) == 0 {
		return out
	}
	out.Total = len(t.Steps)
	anyStarted := false
	for _, st := range t.Steps {
		state, at := StepState(st)
		if state == TaskStateDone {
			out.Done++
			if at > out.CompletedAt {
				out.CompletedAt = at
			}
		} else if out.Current == "" {
			out.Current = st.Name
		}
		for _, a := range st.Assignments {
			if a.StartedAt != "" && (out.StartedAt == "" || a.StartedAt < out.StartedAt) {
				out.StartedAt = a.StartedAt
			}
			if a.Status != TaskPending {
				anyStarted = true
			}
		}
	}
	switch {
	case out.Done == out.Total:
		out.State = TaskStateDone
	case anyStarted || out.Done > 0:
		out.State = TaskStateDoing
		out.CompletedAt = ""
	default:
		out.State = TaskStatePending
		out.CompletedAt = ""
	}
	return out
}

func (t *ProjectTasks) clone() *ProjectTasks {
	if t == nil {
		return &ProjectTasks{Steps: []Step{}}
	}
	c := *t
	c.Steps = make([]Step, len(t.Steps))
	for i, st := range t.Steps {
		st.Assignments = append([]Assignment{}, st.Assignments...)
		c.Steps[i] = st
	}
	return &c
}

// FindAssignment 按分工 ID 找行。
func (t *ProjectTasks) FindAssignment(aid string) (*Step, *Assignment) {
	for i := range t.Steps {
		for j := range t.Steps[i].Assignments {
			if t.Steps[i].Assignments[j].ID == aid {
				return &t.Steps[i], &t.Steps[i].Assignments[j]
			}
		}
	}
	return nil, nil
}

func (s *Store) taskPath(projectID string) string {
	return s.SysPath(TasksDir, projectID+".json")
}

func validTaskProjectID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// loadTasksLocked 读缓存或数据库。调用方须持 taskMu。没有任务时返回空结构。
func (s *Store) loadTasksLocked(projectID string) (*ProjectTasks, error) {
	if s.taskCache == nil {
		s.taskCache = map[string]*ProjectTasks{}
	}
	if t, ok := s.taskCache[projectID]; ok {
		return t, nil
	}
	t, err := s.loadTask(projectID)
	if errors.Is(err, sql.ErrNoRows) {
		t = &ProjectTasks{Steps: []Step{}}
		s.taskCache[projectID] = t
		return t, nil
	}
	if err != nil {
		return nil, err
	}
	s.taskCache[projectID] = t
	return t, nil
}

func (s *Store) saveTasksLocked(projectID string, t *ProjectTasks) error {
	if err := upsertTask(s.db, projectID, t); err != nil {
		return err
	}
	s.taskCache[projectID] = t
	return nil
}

// ProjectTasks 读一个项目的任务（副本）。
func (s *Store) ProjectTasks(projectID string) (*ProjectTasks, error) {
	if !validTaskProjectID(projectID) {
		return nil, ErrNotFound
	}
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	t, err := s.loadTasksLocked(projectID)
	if err != nil {
		return nil, err
	}
	return t.clone(), nil
}

// TaskSummaryOf 项目列表用的摘要。读不出时按没有任务处理。
func (s *Store) TaskSummaryOf(projectID string) TaskSummary {
	if !validTaskProjectID(projectID) {
		return TaskSummary{State: TaskStateNone}
	}
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	t, err := s.loadTasksLocked(projectID)
	if err != nil {
		return TaskSummary{State: TaskStateNone}
	}
	return t.Summary()
}

func clipRunes(v string, n int) (string, bool) {
	v = strings.TrimSpace(v)
	r := []rune(v)
	if len(r) > n {
		return string(r[:n]), false
	}
	return v, true
}

// buildSteps 按提交内容生成新的进度表，沿用旧行的状态；负责人换了的行重新开始。
func buildSteps(old *ProjectTasks, in []StepInput) ([]Step, error) {
	if len(in) > maxSteps {
		return nil, fmt.Errorf("进度最多 %d 条", maxSteps)
	}
	oldSteps := map[string]Step{}
	oldRows := map[string]Assignment{}
	for _, st := range old.Steps {
		oldSteps[st.ID] = st
		for _, a := range st.Assignments {
			oldRows[a.ID] = a
		}
	}
	seenStep := map[string]bool{}
	seenRow := map[string]bool{}
	out := make([]Step, 0, len(in))
	for i, si := range in {
		name, ok := clipRunes(si.Name, maxStepNameRunes)
		if name == "" {
			return nil, fmt.Errorf("第 %d 条进度没有名称", i+1)
		}
		if !ok {
			return nil, fmt.Errorf("进度名称「%s…」过长（最多 %d 字）", name, maxStepNameRunes)
		}
		if len(si.Assignments) > maxAssignees {
			return nil, fmt.Errorf("「%s」最多 %d 人", name, maxAssignees)
		}
		st := Step{ID: si.ID, Name: name, Sort: i + 1, Assignments: []Assignment{}}
		if _, had := oldSteps[st.ID]; st.ID == "" || !had || seenStep[st.ID] {
			st.ID = newID()
		}
		seenStep[st.ID] = true
		for _, ai := range si.Assignments {
			if ai.AccountID <= 0 {
				return nil, fmt.Errorf("「%s」有一行没选负责人", name)
			}
			role, ok := clipRunes(ai.Role, maxRoleNameRunes)
			if !ok {
				return nil, fmt.Errorf("分工「%s…」过长（最多 %d 字）", role, maxRoleNameRunes)
			}
			who, _ := clipRunes(ai.AccountName, maxAssigneeNameRunes)
			a := Assignment{ID: ai.ID, Role: role, AccountID: ai.AccountID, AccountName: who, Status: TaskPending}
			if prev, had := oldRows[a.ID]; a.ID != "" && had && !seenRow[a.ID] {
				if prev.AccountID == a.AccountID {
					a.Status, a.StartedAt, a.CompletedAt = prev.Status, prev.StartedAt, prev.CompletedAt
				}
			} else {
				a.ID = newID()
			}
			seenRow[a.ID] = true
			st.Assignments = append(st.Assignments, a)
		}
		out = append(out, st)
	}
	return out, nil
}

// SaveProjectSteps 整体覆盖进度表。rev 必须等于当前版本。
func (s *Store) SaveProjectSteps(projectID string, rev int, steps []StepInput, by string) (*ProjectTasks, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.projectByIDLocked(projectID); err != nil {
		return nil, err
	}
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	cur, err := s.loadTasksLocked(projectID)
	if err != nil {
		return nil, err
	}
	if cur.Rev != rev {
		return nil, ErrTaskConflict
	}
	built, err := buildSteps(cur, steps)
	if err != nil {
		return nil, err
	}
	next := &ProjectTasks{Rev: cur.Rev + 1, Steps: built, UpdatedAt: now(), UpdatedBy: by}
	if err := s.saveTasksLocked(projectID, next); err != nil {
		return nil, err
	}
	return next.clone(), nil
}

// AddProjectStep 在末尾追加一条进度。
func (s *Store) AddProjectStep(projectID string, rev int, step StepInput, by string) (*ProjectTasks, error) {
	cur, err := s.ProjectTasks(projectID)
	if err != nil {
		return nil, err
	}
	in := make([]StepInput, 0, len(cur.Steps)+1)
	for _, st := range cur.Steps {
		si := StepInput{ID: st.ID, Name: st.Name}
		for _, a := range st.Assignments {
			si.Assignments = append(si.Assignments, AssignmentInput{ID: a.ID, Role: a.Role, AccountID: a.AccountID, AccountName: a.AccountName})
		}
		in = append(in, si)
	}
	step.ID = ""
	for i := range step.Assignments {
		step.Assignments[i].ID = ""
	}
	in = append(in, step)
	return s.SaveProjectSteps(projectID, rev, in, by)
}

// StatusChange SetAssignmentStatus 的结果，供写操作记录。
type StatusChange struct {
	Tasks      *ProjectTasks
	Step       Step
	Assignment Assignment
	StepDone   bool // 这一改让整条进度变成已完成
}

func statusRank(s string) int {
	switch s {
	case TaskDoing:
		return 1
	case TaskDone:
		return 2
	default:
		return 0
	}
}

// SetAssignmentStatus 改一行的状态。from 必须等于当前状态。
// 负责人只能往前一步（未开始→进行中→已完成）；manager 可任意改，退回时清掉对应时间。
func (s *Store) SetAssignmentStatus(projectID, aid, from, to string, actorAccount int, manager bool, by string) (*StatusChange, error) {
	switch to {
	case TaskPending, TaskDoing, TaskDone:
	default:
		return nil, fmt.Errorf("未知状态: %s", to)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.projectByIDLocked(projectID); err != nil {
		return nil, err
	}
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	cur, err := s.loadTasksLocked(projectID)
	if err != nil {
		return nil, err
	}
	next := cur.clone()
	st, a := next.FindAssignment(aid)
	if a == nil {
		return nil, ErrTaskConflict
	}
	if a.Status != from {
		return nil, ErrTaskConflict
	}
	if !manager {
		if actorAccount <= 0 || a.AccountID != actorAccount {
			return nil, ErrTaskDenied
		}
		if statusRank(to) != statusRank(from)+1 {
			return nil, errors.New("只能按 未开始 → 进行中 → 已完成 的顺序推进")
		}
	}
	if to == from {
		return &StatusChange{Tasks: cur.clone(), Step: *st, Assignment: *a}, nil
	}
	before, _ := StepState(*st)
	t := now()
	switch to {
	case TaskPending:
		a.StartedAt, a.CompletedAt = "", ""
	case TaskDoing:
		if a.StartedAt == "" {
			a.StartedAt = t
		}
		a.CompletedAt = ""
	case TaskDone:
		if a.StartedAt == "" {
			a.StartedAt = t
		}
		a.CompletedAt = t
	}
	a.Status = to
	after, _ := StepState(*st)
	next.Rev = cur.Rev + 1
	next.UpdatedAt = t
	next.UpdatedBy = by
	if err := s.saveTasksLocked(projectID, next); err != nil {
		return nil, err
	}
	return &StatusChange{
		Tasks: next.clone(), Step: *st, Assignment: *a,
		StepDone: before != TaskStateDone && after == TaskStateDone,
	}, nil
}

// MyTask 「我的任务」里的一行。
type MyTask struct {
	ProjectID    string `json:"projectId"`
	ProjectName  string `json:"projectName"`
	ShareID      string `json:"shareId"`
	ShareName    string `json:"shareName"`
	Type         string `json:"type,omitempty"`
	StepID       string `json:"stepId"`
	StepName     string `json:"stepName"`
	StepSort     int    `json:"stepSort"`
	StepTotal    int    `json:"stepTotal"`
	AssignmentID string `json:"assignmentId"`
	Role         string `json:"role"`
	Status       string `json:"status"`
	StartedAt    string `json:"startedAt,omitempty"`
	CompletedAt  string `json:"completedAt,omitempty"`
	Rev          int    `json:"rev"`
}

// TasksForAccount 派给某账号的全部行。visible 过滤调用者看不到的共享。
func (s *Store) TasksForAccount(accountID int, visible func(shareID string) bool) []MyTask {
	out := []MyTask{}
	if accountID <= 0 {
		return out
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	for _, p := range s.cfg.Projects {
		if visible != nil && !visible(p.ShareID) {
			continue
		}
		t, err := s.loadTasksLocked(p.ID)
		if err != nil || len(t.Steps) == 0 {
			continue
		}
		shareName := ""
		if sh, err := s.shareByIDLocked(p.ShareID); err == nil {
			shareName = sh.Name
		}
		for _, st := range t.Steps {
			for _, a := range st.Assignments {
				if a.AccountID != accountID {
					continue
				}
				out = append(out, MyTask{
					ProjectID: p.ID, ProjectName: p.Name, ShareID: p.ShareID, ShareName: shareName, Type: p.Type,
					StepID: st.ID, StepName: st.Name, StepSort: st.Sort, StepTotal: len(t.Steps),
					AssignmentID: a.ID, Role: a.Role, Status: a.Status,
					StartedAt: a.StartedAt, CompletedAt: a.CompletedAt, Rev: t.Rev,
				})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Status == TaskDone) != (b.Status == TaskDone) {
			return b.Status == TaskDone
		}
		if a.Status == TaskDone {
			return a.CompletedAt > b.CompletedAt
		}
		if a.ProjectName != b.ProjectName {
			return a.ProjectName < b.ProjectName
		}
		return a.StepSort < b.StepSort
	})
	return out
}

// moveTasksToRecycleLocked 删项目时把任务放进回收站条目。调用方持 mu 写锁。
func (s *Store) moveTasksToRecycleLocked(projectID, recycleID string) {
	if !validTaskProjectID(projectID) {
		return
	}
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	delete(s.taskCache, projectID)
	t, err := s.loadTask(projectID)
	if errors.Is(err, sql.ErrNoRows) {
		return
	}
	if err != nil {
		log.Printf("读取待回收任务失败 %s: %v", projectID, err)
		return
	}
	if recycleID == "" {
		_ = s.deleteTask(projectID)
		return
	}
	if _, err := s.db.Exec(`UPDATE recycle_items SET task_body=? WHERE id=?`, mustJSON(t), recycleID); err != nil {
		log.Printf("任务写入回收站失败 %s: %v", projectID, err)
		return
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM recycle_items WHERE id=?`, recycleID).Scan(&n); err != nil || n == 0 {
		return
	}
	_ = s.deleteTask(projectID)
}

// restoreTasksLocked 还原项目时按新项目 ID 写回任务。调用方持 mu 写锁。
func (s *Store) restoreTasksLocked(recycleID, projectID string) {
	var body string
	err := s.db.QueryRow(`SELECT task_body FROM recycle_items WHERE id=?`, recycleID).Scan(&body)
	if err != nil || body == "" || body == "null" {
		return
	}
	var t ProjectTasks
	if err := parseJSON(body, &t); err != nil {
		log.Printf("回收站任务损坏 %s: %v", recycleID, err)
		return
	}
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	if err := upsertTask(s.db, projectID, &t); err != nil {
		log.Printf("还原任务失败 %s: %v", projectID, err)
		return
	}
	if s.taskCache != nil {
		delete(s.taskCache, projectID)
	}
}
