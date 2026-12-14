package pminstall

import (
	"strings"
	"time"
)

func (e *Env) inspectPMBoxItem(item PMBoxSoftware, cacheModifiedAt time.Time) InstalledPMSoftware {
	exePath := joinInstall(item.InstallLocation, item.ExeName)
	result := InstalledPMSoftware{
		SoftType:        item.SoftType,
		Name:            strings.TrimSpace(item.DisplayName),
		Area:            strings.TrimSpace(item.Area),
		CachedVersion:   strings.TrimSpace(item.Version),
		InstallDate:     item.InstallDate,
		InstallLocation: slashNorm(item.InstallLocation),
		ExeName:         strings.TrimSpace(item.ExeName),
		ExePath:         exePath,
		HasUpdate:       item.HasUpdate,
		UpdateSource:    "品茗盒子缓存",
		DiscoverySource: "品茗盒子工作台",
		CacheModifiedAt: cacheModifiedAt,
		PMBoxVisibility: PMBoxVisible,
	}
	result.ProductKey = productKey(result.SoftType, result.ExePath)

	if isJunkPath(exePath) {
		result.Status = InstallStale
		result.Warning = "品茗盒子有历史记录，但路径指向回收站、临时目录或卸载残留"
		result.EffectiveVersion = result.CachedVersion
		return result
	}

	if !e.VolumeOK(exePath) {
		result.Status = InstallDriveOffline
		result.Warning = "品茗盒子有安装记录，但安装盘当前不可用"
		result.EffectiveVersion = result.CachedVersion
		return result
	}

	info, err := e.Stat(exePath)
	if err != nil || info.IsDir() {
		result.Status = InstallStale
		result.Warning = "品茗盒子有历史记录，但主程序不存在"
		result.EffectiveVersion = result.CachedVersion
		return result
	}

	result.Status = InstallVerified
	result.FileVersion = e.FileVersion(exePath)
	if result.FileVersion != "" {
		result.EffectiveVersion = result.FileVersion
	} else {
		result.EffectiveVersion = result.CachedVersion
	}
	return result
}

func effectiveVersion(fileVer, cached, registry string) string {
	if strings.TrimSpace(fileVer) != "" {
		return strings.TrimSpace(fileVer)
	}
	if strings.TrimSpace(cached) != "" {
		return strings.TrimSpace(cached)
	}
	return strings.TrimSpace(registry)
}

func (r *Report) fillStats() {
	seenExe := map[string]bool{}
	r.ProductCount = len(r.Products)
	r.InstalledCount = 0
	r.StaleCount = 0
	r.DriveOfflineCount = 0
	r.DiscoveredCount = 0
	r.UnknownCount = 0
	for _, p := range r.Products {
		if np := normalizePath(p.ExePath); np != "" {
			seenExe[np] = true
		}
		switch p.Status {
		case InstallVerified:
			r.InstalledCount++
		case InstallStale:
			r.StaleCount++
		case InstallDriveOffline:
			r.DriveOfflineCount++
		case InstallDiscovered:
			r.DiscoveredCount++
		case InstallUnknown:
			r.UnknownCount++
		}
	}
	r.InstanceCount = len(seenExe)
}

func fillUpdateTexts(products []InstalledPMSoftware, freshness string) {
	for i := range products {
		products[i].UpdateText = updateText(products[i], freshness)
		if products[i].PMBoxVisibility == PMBoxVisible {
			products[i].UpdateSource = "品茗盒子缓存"
		}
	}
}
