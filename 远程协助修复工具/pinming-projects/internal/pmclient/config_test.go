package pmclient

import "testing"

func TestPlaceOnDefaultOffAfterMigrate(t *testing.T) {
	c := &Config{PlacesMigrated: true}
	if c.PlaceOn("s1") {
		t.Fatal("新安装未勾选的共享不应挂载")
	}
	c.SetPlaceOn("s1", true)
	if !c.PlaceOn("s1") {
		t.Fatal("勾选后应挂载")
	}
	c.SetPlaceOn("s1", false)
	if c.PlaceOn("s1") {
		t.Fatal("取消后不应挂载")
	}
}

func TestEnsurePlacesMigratedKeepsOldOnShares(t *testing.T) {
	c := &Config{} // 旧配置：总开关缺省为开
	if c.EnsurePlacesMigrated(nil) {
		t.Fatal("还没有共享列表时不应收尾")
	}
	if !c.PlaceOn("a") {
		t.Fatal("迁移前旧总开关开着，未知共享仍应视为开")
	}
	if !c.EnsurePlacesMigrated([]string{"a", "b"}) {
		t.Fatal("拿到共享列表后应迁移")
	}
	if !c.PlacesMigrated || !c.PlaceOn("a") || !c.PlaceOn("b") {
		t.Fatal("旧版开着时应保留当时的共享")
	}
	if c.PlaceOn("c") {
		t.Fatal("迁移后新共享默认不挂")
	}
	if c.AddNetworkPlaces != nil {
		t.Fatal("迁移后应丢掉旧总开关")
	}
	if c.EnsurePlacesMigrated([]string{"c"}) {
		t.Fatal("已迁移不应再改")
	}
}

func TestEnsurePlacesMigratedOldOff(t *testing.T) {
	off := false
	c := &Config{AddNetworkPlaces: &off}
	if !c.EnsurePlacesMigrated(nil) {
		t.Fatal("旧版关着时即使没有共享列表也可以收尾")
	}
	if c.PlaceOn("a") {
		t.Fatal("旧版关着时迁移后仍应全关")
	}
}
