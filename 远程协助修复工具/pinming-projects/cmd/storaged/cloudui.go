package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"pinming-projects/internal/store"
	"time"

	"pinming-projects/internal/license"
	"pinming-projects/internal/pmcloud"
)

// CloudRetainView 界面上「云端保留」一列：没开通云端时 Enabled=false，整列不显示。
type CloudRetainView struct {
	Enabled      bool                      `json:"enabled"`
	Projects     []string                  `json:"projects"`
	Shares       []string                  `json:"retain_shares"`
	Individual   []string                  `json:"individual_projects"`
	Progress     map[string]mirrorProgress `json:"progress"`
	ServiceState string                    `json:"service_state,omitempty"`
}

func (a *App) cloudStorage() (*pmcloud.Storage, error) {
	f, err := license.Load(a.bs.Root)
	if err != nil || f == nil || f.RefreshToken == "" || f.InstallID == "" {
		return nil, errors.New("储存端还没绑定网站账号")
	}
	return &pmcloud.Storage{
		API:       pmcloud.API{Base: a.panelBase(), HTTP: &http.Client{Timeout: 20 * time.Second}},
		InstallID: f.InstallID,
		Refresh:   f.RefreshToken,
	}, nil
}

func (a *App) cloudRetain(projectID, shareID string, on *bool) (CloudRetainView, error) {
	api, err := a.cloudStorage()
	if err != nil {
		if on != nil {
			return CloudRetainView{}, err
		}
		return CloudRetainView{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var st *pmcloud.RetainState
	if shareID != "" {
		st, err = api.ShareRetain(ctx, shareID, *on)
	} else {
		st, err = api.Retain(ctx, projectID, on)
	}
	if err != nil {
		if on == nil && (pmcloud.IsCode(err, "NOT_SUPPORTED") || pmcloud.IsCode(err, "TOKEN_INVALID")) {
			return CloudRetainView{}, nil
		}
		return CloudRetainView{}, err
	}
	if st.Projects == nil {
		st.Projects = []string{}
	}
	if shareID != "" && (st.Shares == nil || containsStr(st.Shares, shareID) != *on) {
		return CloudRetainView{}, errors.New("网站未确认共享云端保留设置，请刷新后重试")
	}
	a.detailScopes.remember("project", a.bs.Root, st.Enabled, st.Projects, nil)
	view := CloudRetainView{Enabled: st.Enabled, Projects: st.Projects, Shares: st.Shares, Individual: st.Individual, Progress: make(map[string]mirrorProgress)}
	if len(st.Projects) > 0 {
		view.ServiceState = serviceState()
	}
	for _, id := range st.Projects {
		if progress, ok := readMirrorProgress(a.bs.Root, id); ok {
			view.Progress[id] = progress
		}
	}
	if on != nil && !*on {
		if projectID != "" && !containsStr(st.Projects, projectID) {
			_ = os.Remove(mirrorProgressPath(a.bs.Root, projectID))
		}
		if shareID != "" {
			projects, e := a.ListAllProjects()
			if e == nil {
				retained := make(map[string]bool, len(st.Projects))
				for _, id := range st.Projects {
					retained[id] = true
				}
				for _, p := range projects {
					if p.ShareID == shareID && !retained[p.ID] {
						_ = os.Remove(mirrorProgressPath(a.bs.Root, p.ID))
					}
				}
			}
		}
	}
	return view, nil
}

// CloudRetainState 哪些项目开着云端保留。
func (a *App) CloudRetainState() (CloudRetainView, error) {
	return a.cloudRetain("", "", nil)
}

// SetCloudRetain 开关某个项目的云端保留。开启后服务几分钟内把本地文件推上去；关闭会删掉云端副本。
func (a *App) SetCloudRetain(projectID string, on bool) (CloudRetainView, error) {
	if projectID == "" {
		return CloudRetainView{}, errors.New("没选项目")
	}
	return a.cloudRetain(projectID, "", &on)
}

// SetShareMirrorRetain controls automatic retention of all projects in a project share.
func (a *App) SetShareMirrorRetain(shareID string, on bool) (CloudRetainView, error) {
	shares, err := a.ListShares()
	if err != nil {
		return CloudRetainView{}, err
	}
	for _, sh := range shares {
		if sh.ID == shareID && sh.Kind != store.ShareKindScan {
			return a.cloudRetain("", shareID, &on)
		}
	}
	return CloudRetainView{}, errors.New("未找到这个项目共享")
}

// CloudPlans 概览里的「云端容量」：已用、总量、扩容套餐、当前订阅。没绑定或网站不支持时返回 nil。
func (a *App) CloudPlans() (map[string]any, error) {
	api, err := a.cloudStorage()
	if err != nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	v, err := api.Plans(ctx)
	if err != nil {
		if pmcloud.IsCode(err, "NOT_SUPPORTED") || pmcloud.IsCode(err, "TOKEN_INVALID") {
			return nil, nil
		}
		return nil, err
	}
	return v, nil
}

// CloudBuyPlan 购买云端扩容：autoRenew=true 连续订阅（每月自动扣余额），false 单月。须用机主账号登录。
func (a *App) CloudBuyPlan(plan string, autoRenew bool) (map[string]any, error) {
	return a.cloudPlanCall(func(ctx context.Context, api pmcloud.API, install string) (map[string]any, error) {
		return pmcloud.PlanBuy(ctx, api, install, plan, autoRenew)
	})
}

// CloudCancelPlan 取消自动续费，用到本期结束。
func (a *App) CloudCancelPlan() (map[string]any, error) {
	return a.cloudPlanCall(func(ctx context.Context, api pmcloud.API, install string) (map[string]any, error) {
		return pmcloud.PlanCancel(ctx, api, install)
	})
}

// CloudBuyTraffic 买云端流量包（储存端在线时云端上传和收回用）。须用机主账号登录。
func (a *App) CloudBuyTraffic(plan string, autoRenew bool) (map[string]any, error) {
	return a.cloudPlanCall(func(ctx context.Context, api pmcloud.API, install string) (map[string]any, error) {
		return pmcloud.TrafficBuy(ctx, api, install, plan, autoRenew)
	})
}

// CloudCancelTraffic 取消流量包自动续费。
func (a *App) CloudCancelTraffic() (map[string]any, error) {
	return a.cloudPlanCall(func(ctx context.Context, api pmcloud.API, install string) (map[string]any, error) {
		return pmcloud.TrafficCancel(ctx, api, install)
	})
}

func (a *App) cloudPlanCall(fn func(context.Context, pmcloud.API, string) (map[string]any, error)) (map[string]any, error) {
	tok := a.token()
	if tok == "" {
		return nil, errors.New("请先在右上角用储存端机主的账号登录")
	}
	f, err := license.Load(a.bs.Root)
	if err != nil || f == nil || f.InstallID == "" {
		return nil, errors.New("储存端还没绑定网站账号")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return fn(ctx, pmcloud.API{Base: a.panelBase(), Token: tok, HTTP: &http.Client{Timeout: 30 * time.Second}}, f.InstallID)
}
