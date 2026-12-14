package main

import (
	"testing"

	"pinming-projects/internal/pmclient"
)

func TestPlaceDoctorHasFourChecks(t *testing.T) {
	a := NewApp(&pmclient.Config{})
	r := a.PlaceDoctor()
	if len(r.Checks) != 4 {
		t.Fatalf("应有 4 项，得到 %d", len(r.Checks))
	}
	ids := map[string]bool{}
	for _, c := range r.Checks {
		ids[c.ID] = true
	}
	for _, id := range []string{"webclient", "dav", "storage", "proxy"} {
		if !ids[id] {
			t.Fatalf("缺少检查项 %s", id)
		}
	}
}
