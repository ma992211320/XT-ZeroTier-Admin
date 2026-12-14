//go:build !windows

package lockhost

import "pinming-remote/internal/model"

// CollectStatus 非 Windows 桩。
func CollectStatus() model.Status {
	return model.Status{Kind: "status"}
}
