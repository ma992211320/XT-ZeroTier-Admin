package main

import (
	"encoding/json"
	"fmt"

	"pinming-projects/internal/proto"
)

// 项目任务的绑定。进度表是嵌套切片，统一以 JSON 字符串回传，避免 Wails 丢数据。

func toJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ProjectTasksJSON 项目进度（含 rev、能否编辑）。
func (a *App) ProjectTasksJSON(projectID string) (string, error) {
	if err := a.requireConn(); err != nil {
		return "", err
	}
	t, err := a.cli.ProjectTasks(projectID)
	if err != nil {
		return "", err
	}
	return toJSON(t)
}

// AssigneesJSON 派工下拉名单。
func (a *App) AssigneesJSON() (string, error) {
	if err := a.requireConn(); err != nil {
		return "", err
	}
	list, err := a.cli.Assignees()
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []proto.Assignee{}
	}
	return toJSON(list)
}

// SaveProjectSteps 整体保存进度表。stepsJSON 为 [{id,name,assignments:[{id,role,accountId}]}]。
func (a *App) SaveProjectSteps(projectID string, rev int, stepsJSON string) (string, error) {
	if err := a.requireConn(); err != nil {
		return "", err
	}
	var steps []proto.TaskStepInput
	if err := json.Unmarshal([]byte(stepsJSON), &steps); err != nil {
		return "", fmt.Errorf("进度格式不正确")
	}
	t, err := a.cli.SaveSteps(projectID, proto.TaskStepsReq{Rev: rev, Steps: steps})
	if err != nil {
		return "", err
	}
	return toJSON(t)
}

// SetTaskStatus 改一行分工状态。from 为界面上看到的状态，对不上时储存端提示刷新。
func (a *App) SetTaskStatus(projectID, assignmentID, from, to string) (string, error) {
	if err := a.requireConn(); err != nil {
		return "", err
	}
	t, err := a.cli.SetTaskStatus(projectID, assignmentID, proto.TaskStatusReq{From: from, To: to})
	if err != nil {
		return "", err
	}
	return toJSON(t)
}

// MyTasks 我的任务（平铺列表）。
func (a *App) MyTasks() ([]proto.MyTask, error) {
	if err := a.requireConn(); err != nil {
		return nil, err
	}
	list, err := a.cli.MyTasks()
	if list == nil {
		list = []proto.MyTask{}
	}
	return list, err
}
