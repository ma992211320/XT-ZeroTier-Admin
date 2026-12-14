package pminstall

import (
	"context"
	"errors"
	"strings"
	"time"
)

func (e *Env) run(ctx context.Context) Report {
	r := Report{}

	boxExe := e.locateBox()
	if boxExe != "" {
		r.Box.Installed = true
		r.Box.ExePath = boxExe
		r.Box.Name = "品茗盒子+"
		r.Box.Version = e.FileVersion(boxExe)
		r.Commons = append(r.Commons, CommonComponent{
			Name: "品茗盒子+", Kind: "box", Version: r.Box.Version,
			ExePath: boxExe, Installed: true,
		})
	} else {
		r.Commons = append(r.Commons, CommonComponent{Name: "品茗盒子+", Kind: "box"})
	}

	pmnet := e.locatePmNet(boxExe)
	if pmnet != "" {
		r.Commons = append(r.Commons, CommonComponent{
			Name: "PmNet", Kind: "pmnet", Version: e.FileVersion(pmnet),
			ExePath: pmnet, Installed: true,
		})
	} else {
		r.Commons = append(r.Commons, CommonComponent{Name: "PmNet", Kind: "pmnet"})
	}

	cachePath := e.cachePathOf(boxExe)
	r.CachePath = cachePath
	r.Box.CachePath = cachePath

	var cache *PMBoxSoftDictionary
	var cacheMod time.Time
	if cachePath != "" {
		data, err := e.ReadFile(cachePath)
		if err != nil {
			r.Box.CacheError = "无法读取工作台缓存"
		} else {
			st, _ := e.Stat(cachePath)
			if st != nil {
				cacheMod = st.ModTime()
			}
			parsed, perr := readPMBoxSoftwareCache(data)
			if perr != nil {
				r.Box.CacheError = perr.Error()
			} else {
				cache = parsed
				r.CacheReadable = true
				r.Box.CacheReadable = true
				r.CacheModifiedAt = cacheMod
				if !cacheMod.IsZero() {
					r.CacheTimeText = cacheMod.Format("2006-01-02 15:04")
				}
			}
		}
	} else if boxExe == "" {
		r.Box.CacheError = "未安装品茗盒子+或未定位到 PMBox.exe"
	}

	r.CacheFreshness, r.CacheWarning = cacheFreshness(e.Now, cacheMod)
	if !r.CacheReadable {
		if boxExe == "" || cachePath == "" {
			r.CacheFreshness = "unknown"
		} else if r.Box.CacheError != "" {
			r.CacheFreshness = "unknown"
		}
	}

	boxOK := r.CacheReadable
	var products []InstalledPMSoftware
	seenKey := map[string]bool{}

	if cache != nil {
		for _, item := range cache.SoftList {
			if !isPMBoxInstallCandidate(item) {
				continue
			}
			if isExcludedName(item.ExeName) {
				continue
			}
			info := e.inspectPMBoxItem(item, cacheMod)
			if isExcludedPath(info.ExePath) && info.Status != InstallDriveOffline {
				continue
			}
			if seenKey[info.ProductKey] {
				continue
			}
			seenKey[info.ProductKey] = true
			products = append(products, info)
		}
	}

	var found []foundExe
	found = append(found, e.discoverUninstall()...)
	found = append(found, e.discoverProcesses()...)
	found = append(found, e.discoverShortcuts()...)
	for _, extra := range e.ExtraEXEs {
		found = append(found, e.foundFromPath(extra, "手动选择"))
	}

	scanCtx, cancel := context.WithTimeout(ctx, e.ScanTimeout)
	defer cancel()
	if scanCtx.Err() != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			r.ScanWarning = "目录扫描已取消"
		} else {
			r.ScanWarning = "目录扫描超时，已返回已收集结果"
		}
	} else {
		found = append(found, e.scanDirs(scanCtx)...)
		if err := scanCtx.Err(); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				r.ScanWarning = "目录扫描超时，已返回已收集结果"
			} else {
				r.ScanWarning = "目录扫描已取消"
			}
		}
	}

	for _, f := range found {
		products = e.mergeFound(products, f, boxOK)
	}

	fillUpdateTexts(products, r.CacheFreshness)
	r.Products = products
	r.fillStats()
	return r
}

func (e *Env) mergeFound(products []InstalledPMSoftware, f foundExe, boxOK bool) []InstalledPMSoftware {
	if strings.TrimSpace(f.Path) == "" {
		return products
	}
	if isExcludedName(baseOf(f.Path)) || isExcludedPath(f.Path) {
		return products
	}
	if !f.Exists {
		// 快捷方式等失效目标：无盒子记录则丢弃，不造历史
		return products
	}

	if i := matchProduct(products, f); i >= 0 {
		p := &products[i]
		if p.FileVersion == "" {
			p.FileVersion = e.FileVersion(f.Path)
		}
		if p.RegistryVersion == "" && f.Version != "" {
			p.RegistryVersion = f.Version
		}
		p.EffectiveVersion = effectiveVersion(p.FileVersion, p.CachedVersion, p.RegistryVersion)
		if (p.Status == InstallStale || p.Status == InstallDriveOffline) && p.PMBoxVisibility == PMBoxVisible {
			p.Status = InstallVerified
			p.Warning = ""
			if p.FileVersion == "" {
				p.FileVersion = e.FileVersion(f.Path)
			}
			p.EffectiveVersion = effectiveVersion(p.FileVersion, p.CachedVersion, p.RegistryVersion)
		}
		return products
	}

	name := strings.TrimSpace(f.Name)
	status := InstallDiscovered
	warn := ""
	if name == "" && !isKnownBusiness(baseOf(f.Path)) {
		status = InstallUnknown
		name = baseOf(f.Path)
		warn = "发现疑似品茗程序，但无法确认产品类型"
	}
	if name == "" {
		name = strings.TrimSuffix(baseOf(f.Path), filepathExt(baseOf(f.Path)))
	}
	if !isKnownBusiness(baseOf(f.Path)) && !containsPinming(name) && !containsPinming(f.Path) {
		status = InstallUnknown
		if warn == "" {
			warn = "发现疑似品茗程序，但无法确认产品类型"
		}
	}

	vis := PMBoxNotVisible
	if !boxOK {
		vis = PMBoxUnavailable
	}

	fv := e.FileVersion(f.Path)
	item := InstalledPMSoftware{
		SoftType:         0,
		Name:             name,
		CachedVersion:    "",
		FileVersion:      fv,
		RegistryVersion:  f.Version,
		EffectiveVersion: effectiveVersion(fv, "", f.Version),
		InstallLocation:  dirOf(f.Path),
		ExeName:          baseOf(f.Path),
		ExePath:          f.Path,
		Status:           status,
		DiscoverySource:  f.Source,
		PMBoxVisibility:  vis,
		Warning:          warn,
	}
	item.ProductKey = productKey(item.SoftType, item.ExePath)
	if item.Area == "" {
		item.Area = f.Area
	}
	return append(products, item)
}

func matchProduct(products []InstalledPMSoftware, f foundExe) int {
	np := normalizePath(f.Path)
	base := strings.ToLower(baseOf(f.Path))
	dir := normalizePath(dirOf(f.Path))

	for i, p := range products {
		if normalizePath(p.ExePath) == np {
			return i
		}
	}
	for i, p := range products {
		if strings.EqualFold(p.ExeName, baseOf(f.Path)) && normalizePath(p.InstallLocation) == dir {
			return i
		}
		if strings.ToLower(baseOf(p.ExePath)) == base && normalizePath(dirOf(p.ExePath)) == dir {
			return i
		}
	}
	if strings.TrimSpace(f.Name) != "" {
		for i, p := range products {
			if p.Name != f.Name {
				continue
			}
			if f.Area != "" && p.Area != f.Area {
				continue
			}
			if f.Version == "" || f.Version == p.EffectiveVersion || f.Version == p.CachedVersion || f.Version == p.FileVersion {
				return i
			}
		}
	}
	return -1
}

func filepathExt(name string) string {
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return ""
	}
	return name[i:]
}
