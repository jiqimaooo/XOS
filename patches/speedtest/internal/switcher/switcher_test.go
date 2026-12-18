package switcher

import (
	"context"
	"testing"
	"time"

	"xos-speedtest/internal/config"
	"xos-speedtest/internal/openclash"
)

func TestDryRunHighTrafficBoostAndIdleReturn(t *testing.T) {
	dir := t.TempDir()
	cfgMgr, err := config.NewManager(dir)
	if err != nil {
		t.Fatalf("new config mgr: %v", err)
	}

	rule := config.SwitchRule{
		ID:                   "r-test",
		Name:                 "主力升舱规则",
		Enabled:              true,
		Group:                "🚀 Proxies",
		NormalTarget:         "【ProviderB】🇭🇰 HK",
		BoostTarget:          "【ProviderA】🇭🇰 HK",
		FallbackTarget:       "【ProviderA】自动选择",
		TriggerOnHighTraffic: true,
		HighTrafficKBps:      2000,
		HighTrafficHoldSec:   6,
		CooldownMin:          1,
		AutoReturnEnable:     true,
		ReturnBelowKBps:      300,
		ReturnIdleMin:        1,
	}
	cfg := cfgMgr.Get()
	cfg.Switcher.Enabled = true
	cfg.Switcher.DryRun = true
	cfg.Switcher.Rules = []config.SwitchRule{rule}
	if err := cfgMgr.Save(&cfg); err != nil {
		t.Fatalf("save cfg: %v", err)
	}

	sw := New(dir, cfgMgr, openclash.NewClient(), nil, nil)
	sel := openclash.ProxySelection{
		Group:      "🚀 Proxies",
		Now:        "【ProviderB】🇭🇰 HK",
		LeafNode:   "🇭🇰 Hong Kong | 01",
		Selectable: true,
	}
	ocInfo := &openclash.RuntimeInfo{OpenClashRun: false}
	base := time.Date(2026, 12, 18, 15, 0, 0, 0, time.Local)

	// 连续 3 次 2 秒高流量（合计 6 秒），应触发一次演练升舱
	for i := 0; i < 3; i++ {
		sw.evaluateRule(context.Background(), base.Add(time.Duration(i*2)*time.Second), 2, cfg, ocInfo, rule, sel, 3*1024*1024, 0, 5, nil, false)
	}
	st := sw.Status(context.Background())
	if len(st.Events) != 1 || st.Events[0].Action != "boost" || !st.Events[0].DryRun || st.Events[0].To != "【ProviderA】🇭🇰 HK" {
		t.Fatalf("expected 1 dry-run boost event, got %+v", st.Events)
	}

	// 冷却期内再次触发，不应刷出第二条事件
	sw.evaluateRule(context.Background(), base.Add(20*time.Second), 2, cfg, ocInfo, rule, sel, 4*1024*1024, 0, 5, nil, false)
	if len(sw.Status(context.Background()).Events) != 1 {
		t.Fatalf("expected cooldown to suppress duplicate switch")
	}

	// 冷却期结束后低流量持续满 1 分钟，应触发演练回切日常档
	afterCooldown := base.Add(90 * time.Second)
	for i := 0; i < 30; i++ {
		sw.evaluateRule(context.Background(), afterCooldown.Add(time.Duration(i*2)*time.Second), 2, cfg, ocInfo, rule, sel, 50*1024, 0, 1, nil, false)
	}
	st2 := sw.Status(context.Background())
	if len(st2.Events) != 2 || st2.Events[0].Action != "return" || st2.Events[0].To != "【ProviderB】🇭🇰 HK" {
		t.Fatalf("expected dry-run return event at head, got %+v", st2.Events)
	}
}

func TestSimpleAndDetailedScheduleModes(t *testing.T) {
	// 1. 跨午夜与 24:00 边界验证
	if !MatchTimeRange(18*60, "18:00", "24:00") || !MatchTimeRange(23*60+59, "18:00", "24:00") {
		t.Fatalf("expected 18:00~24:00 to cover evening")
	}
	if MatchTimeRange(17*60+59, "18:00", "24:00") {
		t.Fatalf("expected 17:59 outside 18:00~24:00")
	}
	if !MatchTimeRange(23*60, "20:00", "01:00") || !MatchTimeRange(30, "20:00", "01:00") || MatchTimeRange(120, "20:00", "01:00") {
		t.Fatalf("cross-midnight range 20:00~01:00 mismatch")
	}

	// 2. 简单自定义（高峰段 + 平时段）实机模拟切换
	dir := t.TempDir()
	cfgMgr, _ := config.NewManager(dir)
	rule := config.SwitchRule{
		ID:               "r-sched",
		Name:             "晚高峰定时切流",
		Enabled:          true,
		Mode:             "schedule",
		Group:            "🚀 Proxies",
		ScheduleMode:     "simple",
		SimplePeakStart:  "18:00",
		SimplePeakEnd:    "24:00",
		SimplePeakTarget: "【ProviderA】🇭🇰 HK",
		SimpleOffTarget:  "【ProviderC】自动选择",
	}
	cfg := cfgMgr.Get()
	cfg.Switcher.Enabled = true
	cfg.Switcher.DryRun = true
	cfg.Switcher.Rules = []config.SwitchRule{rule}
	_ = cfgMgr.Save(&cfg)

	sw := New(dir, cfgMgr, openclash.NewClient(), nil, nil)
	sel := openclash.ProxySelection{Group: "🚀 Proxies", Now: "【ProviderC】自动选择", Selectable: true}
	ocInfo := &openclash.RuntimeInfo{OpenClashRun: false}

	// 18:30 命中高峰段 -> 自动切至 【ProviderA】🇭🇰 HK
	tPeak := time.Date(2026, 12, 18, 18, 30, 0, 0, time.Local)
	sw.evaluateRule(context.Background(), tPeak, 2, cfg, ocInfo, rule, sel, 0, 0, 1, nil, false)
	// 19:00 仍在同一高峰段 -> 不重复触发
	sw.evaluateRule(context.Background(), tPeak.Add(30*time.Minute), 2, cfg, ocInfo, rule, sel, 0, 0, 1, nil, false)
	if len(sw.Status(context.Background()).Events) != 1 || sw.Status(context.Background()).Events[0].To != "【ProviderA】🇭🇰 HK" {
		t.Fatalf("expected 1 schedule switch to peak, got %+v", sw.Status(context.Background()).Events)
	}

	// 次日 00:05 回到平时段 -> 自动切回 【ProviderC】自动选择
	tOff := time.Date(2026, 12, 19, 0, 5, 0, 0, time.Local)
	sw.evaluateRule(context.Background(), tOff, 2, cfg, ocInfo, rule, sel, 0, 0, 1, nil, false)
	evs := sw.Status(context.Background()).Events
	if len(evs) != 2 || evs[0].Action != "schedule" || evs[0].To != "【ProviderC】自动选择" {
		t.Fatalf("expected schedule return to off-peak, got %+v", evs)
	}

	// 3. 详细自定义多时段验证
	detRule := config.SwitchRule{
		Mode:            "schedule",
		ScheduleMode:    "detailed",
		DetailedDefault: "【ProviderC】自动选择",
		DetailedSlots: []config.TimeSlotRule{
			{Label: "凌晨省流", Start: "00:00", End: "08:00", Target: "【ProviderB】🇭🇰 HK"},
			{Label: "晚高峰主力", Start: "19:00", End: "23:30", Target: "【ProviderA】🇭🇰 HK"},
		},
	}
	if tgt, _, ok := ResolveScheduledTarget(detRule, time.Date(2026, 12, 18, 3, 0, 0, 0, time.Local)); !ok || tgt != "【ProviderB】🇭🇰 HK" {
		t.Fatalf("detailed 03:00 mismatch: %s %v", tgt, ok)
	}
	if tgt, _, ok := ResolveScheduledTarget(detRule, time.Date(2026, 12, 18, 14, 0, 0, 0, time.Local)); ok || tgt != "【ProviderC】自动选择" {
		t.Fatalf("detailed 14:00 fallback mismatch: %s %v", tgt, ok)
	}
	if tgt, _, ok := ResolveScheduledTarget(detRule, time.Date(2026, 12, 18, 21, 0, 0, 0, time.Local)); !ok || tgt != "【ProviderA】🇭🇰 HK" {
		t.Fatalf("detailed 21:00 mismatch: %s %v", tgt, ok)
	}
}

func TestRankCandidatesAutoSelect(t *testing.T) {
	options := []string{"DIRECT", "📊 订阅信息", "【ProviderB】🇭🇰 HK", "【ProviderC】自动选择", "【ProviderA】🇭🇰 HK"}
	selections := map[string]openclash.ProxySelection{
		"【ProviderB】🇭🇰 HK": {Group: "【ProviderB】🇭🇰 HK", LeafNode: "hk-b-1", All: []string{"hk-b-1"}},
		"【ProviderC】自动选择":  {Group: "【ProviderC】自动选择", LeafNode: "hk-c-1", All: []string{"hk-c-1"}},
		"【ProviderA】🇭🇰 HK": {Group: "【ProviderA】🇭🇰 HK", LeafNode: "hk-a-1", All: []string{"hk-a-1"}},
	}
	speeds := map[string]int64{
		"hk-b-1": 2 * 1024 * 1024,
		"hk-c-1": 8 * 1024 * 1024,
		"hk-a-1": 15 * 1024 * 1024,
	}

	// 排除当前正在用的 【ProviderB】🇭🇰 HK，应优先排 【ProviderA】🇭🇰 HK (15MB/s) 再排 【ProviderC】自动选择 (8MB/s)
	ranked := rankCandidates(options, selections, speeds, []string{"【ProviderB】🇭🇰 HK"})
	if len(ranked) != 2 {
		t.Fatalf("expected 2 ranked candidates, got %d (%+v)", len(ranked), ranked)
	}
	if ranked[0].Option != "【ProviderA】🇭🇰 HK" || ranked[1].Option != "【ProviderC】自动选择" {
		t.Fatalf("unexpected ranking order: %+v", ranked)
	}
}

func TestLastSwitchAtZeroAndRestore(t *testing.T) {
	dir := t.TempDir()
	cfgMgr, err := config.NewManager(dir)
	if err != nil {
		t.Fatalf("new cfgMgr: %v", err)
	}
	rule := config.SwitchRule{
		ID:           "r-zero",
		Name:         "重启零值校验",
		Enabled:      true,
		Mode:         "load",
		Group:        "🚀 Proxies",
		NormalTarget: "【ProviderC】自动选择",
		BoostTarget:  "【ProviderA】🇭🇰 HK",
	}
	cfg := cfgMgr.Get()
	cfg.Switcher.Enabled = true
	cfg.Switcher.DryRun = true
	cfg.Switcher.Rules = []config.SwitchRule{rule}
	if err := cfgMgr.Save(&cfg); err != nil {
		t.Fatalf("save cfg: %v", err)
	}

	sw := New(dir, cfgMgr, openclash.NewClient(), nil, nil)
	sel := openclash.ProxySelection{Group: "🚀 Proxies", Now: "【ProviderC】自动选择", Selectable: true}
	ocInfo := &openclash.RuntimeInfo{OpenClashRun: false}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)

	// 评估一次但不触发切换，LastSwitchAt 必须为 0，绝不能是 -62135596800
	sw.evaluateRule(context.Background(), now, 2, cfg, ocInfo, rule, sel, 100*1024, 0, 1, nil, false)
	st := sw.Status(context.Background())
	if got := st.RuleStatuses["r-zero"].LastSwitchAt; got != 0 {
		t.Fatalf("expected LastSwitchAt=0 before any switch, got %d", got)
	}

	// 写入一条事件并重建 Switcher 模拟守护进程重启，应恢复出正整数时间戳
	wantTS := now.Unix()
	sw.appendEvent(SwitchEvent{TS: wantTS, RuleID: "r-zero", Group: "🚀 Proxies", Action: "boost", DryRun: true})
	sw2 := New(dir, cfgMgr, openclash.NewClient(), nil, nil)
	sw2.evaluateRule(context.Background(), now.Add(5*time.Second), 2, cfg, ocInfo, rule, sel, 100*1024, 0, 1, nil, false)
	st2 := sw2.Status(context.Background())
	if got := st2.RuleStatuses["r-zero"].LastSwitchAt; got != wantTS {
		t.Fatalf("expected restored LastSwitchAt=%d, got %d", wantTS, got)
	}
}
