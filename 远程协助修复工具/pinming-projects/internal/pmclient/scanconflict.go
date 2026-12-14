package pmclient

import (
	"path/filepath"
	"strconv"
	"strings"
)

// 扫描共享是原始资料目录，同名文件很常见。上传前先列出目标文件夹，
// 撞名的交给前端逐个问：改名另存（默认「名字 (1).ext」）、替换或跳过。

// ScanConflict 与目标文件夹里已有文件同名的一项。
type ScanConflict struct {
	Path    string `json:"path"`    // 本机文件
	Dir     string `json:"dir"`     // 目标文件夹，扫描共享内相对路径，空为根
	Name    string `json:"name"`    // 原文件名
	Suggest string `json:"suggest"` // 默认新名字
	IsDir   bool   `json:"isDir"`   // 撞上的是同名文件夹，只能改名或跳过
}

// ScanUploadPlan 上传前的同名检查结果。
// Taken 按目标文件夹列出已占用的名字（小写），前端校验改名用。
type ScanUploadPlan struct {
	Conflicts []ScanConflict      `json:"conflicts"`
	Taken     map[string][]string `json:"taken"`
}

// ScanDecision 用户对一个同名文件的处理：rename / replace / skip。
type ScanDecision struct {
	Action string `json:"action"`
	Name   string `json:"name"`
}

// PlanScanUpload 展开待传路径，找出与目标文件夹已有文件同名的项。
// 目标文件夹还不存在或列不出来时按空处理：真撞上了储存端也会另存为「名字 (2)」，不会覆盖。
func (c *Client) PlanScanUpload(shareID, scanPath string, paths []string) (*ScanUploadPlan, error) {
	files, _, err := expandUploads(paths)
	if err != nil {
		return nil, err
	}
	return planScanUpload(files, scanPath, func(dir string) map[string]bool {
		names := map[string]bool{}
		entries, err := c.ScanList(shareID, dir)
		if err != nil {
			return names
		}
		for _, e := range entries {
			names[strings.ToLower(e.Name)] = e.IsDir
		}
		return names
	}), nil
}

// planScanUpload 纯计算部分。list 返回某文件夹已有名字（小写）→ 是否文件夹。
// Windows 文件名不分大小写，比较一律用小写。
func planScanUpload(files []UploadItem, scanPath string, list func(dir string) map[string]bool) *ScanUploadPlan {
	plan := &ScanUploadPlan{Conflicts: []ScanConflict{}, Taken: map[string][]string{}}
	existing := map[string]map[string]bool{}
	taken := map[string]map[string]bool{} // 已有 + 本批次原名
	used := map[string]map[string]bool{}  // taken + 已给出的建议名
	for _, f := range files {
		dir := joinRel(scanPath, f.RelDir)
		if existing[dir] == nil {
			existing[dir] = list(dir)
			taken[dir] = map[string]bool{}
			used[dir] = map[string]bool{}
			for n := range existing[dir] {
				taken[dir][n] = true
				used[dir][n] = true
			}
		}
		name := filepath.Base(f.Path)
		key := strings.ToLower(name)
		if !taken[dir][key] {
			taken[dir][key] = true
			if !used[dir][key] {
				used[dir][key] = true
				continue
			}
			// 本批次原名撞上了前面给出的建议名：照样算冲突
		}
		sug := suggestName(name, used[dir])
		used[dir][strings.ToLower(sug)] = true
		plan.Conflicts = append(plan.Conflicts, ScanConflict{
			Path: f.Path, Dir: dir, Name: name, Suggest: sug, IsDir: existing[dir][key],
		})
	}
	for _, cf := range plan.Conflicts {
		if _, ok := plan.Taken[cf.Dir]; ok {
			continue
		}
		names := make([]string, 0, len(taken[cf.Dir]))
		for n := range taken[cf.Dir] {
			names = append(names, n)
		}
		plan.Taken[cf.Dir] = names
	}
	return plan
}

// suggestName 「名字 (1).ext」起往上找第一个没被占用的。
func suggestName(name string, used map[string]bool) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 10000; i++ {
		cand := stem + " (" + strconv.Itoa(i) + ")" + ext
		if !used[strings.ToLower(cand)] {
			return cand
		}
	}
	return name
}
