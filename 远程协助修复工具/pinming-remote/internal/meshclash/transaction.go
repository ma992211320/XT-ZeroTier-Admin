package meshclash

import "fmt"

// TakeoverTransaction records the ordering guarantee around two independent
// route owners. Nothing pauses Clash before Prepare succeeds; any later failure
// restores the saved state, including legacy handoffs paused by an older build.
type TakeoverTransaction struct {
	AlreadyPaused                                      bool
	Prepare, Pause, Activate, Verify, Commit, Rollback func() error
}
type TakeoverError struct {
	Stage           string
	Cause, Recovery error
}

func (e *TakeoverError) Error() string {
	if e.Recovery != nil {
		return fmt.Sprintf("XT 接手在%s失败：%v；恢复 Clash 也失败：%v（恢复记录保留）", e.Stage, e.Cause, e.Recovery)
	}
	return fmt.Sprintf("XT 接手在%s失败：%v", e.Stage, e.Cause)
}
func RunTakeover(t TakeoverTransaction) error {
	paused := t.AlreadyPaused
	for _, step := range []struct {
		name string
		run  func() error
	}{{"备用出口准备", t.Prepare}, {"暂停 Clash", t.Pause}, {"启动 XT", t.Activate}, {"验证出口", t.Verify}, {"提交接手状态", t.Commit}} {
		if step.name == "暂停 Clash" {
			paused = true
		}
		if step.run == nil {
			continue
		}
		if err := step.run(); err != nil {
			failure := &TakeoverError{Stage: step.name, Cause: err}
			if paused && t.Rollback != nil {
				failure.Recovery = t.Rollback()
			}
			return failure
		}
	}
	return nil
}
