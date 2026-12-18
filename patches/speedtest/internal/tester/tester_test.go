package tester

import (
	"testing"

	"xos-speedtest/internal/config"
	"xos-speedtest/internal/openclash"
)

func TestStartSyncValidationRejectsBadInput(t *testing.T) {
	dir := t.TempDir()
	cfgMgr, err := config.NewManager(dir)
	if err != nil {
		t.Fatalf("new cfgMgr: %v", err)
	}
	r := NewRunner(cfgMgr, openclash.NewClient(), dir, nil)

	// 1. 全开关关闭应同步拒绝
	if _, err := r.Start(TestRequest{}); err == nil {
		t.Fatalf("expected error when all checks disabled")
	}
	if r.IsRunning() {
		t.Fatalf("runner must stay idle after rejected start")
	}

	// 2. 非法外部 YAML 应同步拒绝，绝不返回 ok:true 再后台报错
	if _, err := r.Start(TestRequest{
		SourceMode:  "external",
		ExternalRaw: ":::invalid_yaml[[[{",
		EnableDelay: true,
	}); err == nil {
		t.Fatalf("expected sync error for invalid external YAML")
	}
	if r.IsRunning() {
		t.Fatalf("runner must release running lock after invalid external YAML")
	}

	// 3. 空节点外部 YAML 也应同步拒绝
	if _, err := r.Start(TestRequest{
		SourceMode:  "external",
		ExternalRaw: "proxies: []\n",
		EnableDelay: true,
	}); err == nil {
		t.Fatalf("expected sync error for empty external YAML")
	}
	if r.IsRunning() {
		t.Fatalf("runner must release running lock after empty external YAML")
	}
}
