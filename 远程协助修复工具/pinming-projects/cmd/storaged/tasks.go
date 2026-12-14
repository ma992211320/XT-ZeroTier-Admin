package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"pinming-projects/internal/proto"
)

// 项目任务的绑定。储存端本机以管理员身份调用户接口；进度表以 JSON 字符串回传，避免 Wails 丢嵌套切片。

func jsonString(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func stepsPath(projectID string) string {
	return "/api/projects/" + url.PathEscape(projectID) + "/steps"
}

// ProjectTasksJSON 项目进度明细。
func (a *App) ProjectTasksJSON(projectID string) (string, error) {
	var out proto.ProjectTasks
	if err := a.cli.get(stepsPath(projectID), &out); err != nil {
		return "", err
	}
	return jsonString(out)
}

// AssigneesJSON 可派工的人。
func (a *App) AssigneesJSON() (string, error) {
	out := []proto.Assignee{}
	if err := a.cli.get("/api/assignees", &out); err != nil {
		return "", err
	}
	return jsonString(out)
}

// SaveProjectSteps 整体保存进度表（创建、改名、换人、改分工）。
func (a *App) SaveProjectSteps(projectID string, rev int, stepsJSON string) (string, error) {
	var steps []proto.TaskStepInput
	if err := json.Unmarshal([]byte(stepsJSON), &steps); err != nil {
		return "", fmt.Errorf("进度格式不正确")
	}
	var out proto.ProjectTasks
	if err := a.cli.call(http.MethodPut, stepsPath(projectID), proto.TaskStepsReq{Rev: rev, Steps: steps}, &out); err != nil {
		return "", err
	}
	return jsonString(out)
}

// SetTaskStatus 代为改某行状态或退回。
func (a *App) SetTaskStatus(projectID, assignmentID, from, to string) (string, error) {
	var out proto.ProjectTasks
	path := "/api/projects/" + url.PathEscape(projectID) + "/assignments/" + url.PathEscape(assignmentID) + "/status"
	if err := a.cli.call(http.MethodPost, path, proto.TaskStatusReq{From: from, To: to}, &out); err != nil {
		return "", err
	}
	return jsonString(out)
}
