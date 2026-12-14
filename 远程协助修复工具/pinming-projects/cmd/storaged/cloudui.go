package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"pinming-projects/internal/license"
	"pinming-projects/internal/pmcloud"
)

// CloudRetainView 界面上「云端保留」一列：没开通云端时 Enabled=false，整列不显示。
type CloudRetainView struct {
	Enabled  bool     `json:"enabled"`
	Projects []string `json:"projects"`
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

func (a *App) cloudRetain(projectID string, on *bool) (CloudRetainView, error) {
	api, err := a.cloudStorage()
	if err != nil {
		return CloudRetainView{}, nil // 没绑定就当没开通，不报错
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, err := api.Retain(ctx, projectID, on)
	if err != nil {
		if on == nil && (pmcloud.IsCode(err, "NOT_SUPPORTED") || pmcloud.IsCode(err, "TOKEN_INVALID")) {
			return CloudRetainView{}, nil
		}
		return CloudRetainView{}, err
	}
	if st.Projects == nil {
		st.Projects = []string{}
	}
	return CloudRetainView{Enabled: st.Enabled, Projects: st.Projects}, nil
}

// CloudRetainState 哪些项目开着云端保留。
func (a *App) CloudRetainState() (CloudRetainView, error) {
	return a.cloudRetain("", nil)
}

// SetCloudRetain 开关某个项目的云端保留。开启后服务几分钟内把本地文件推上去；关闭会删掉云端副本。
func (a *App) SetCloudRetain(projectID string, on bool) (CloudRetainView, error) {
	if projectID == "" {
		return CloudRetainView{}, errors.New("没选项目")
	}
	return a.cloudRetain(projectID, &on)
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
