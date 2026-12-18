package storage

import (
	"strings"
	"testing"
	"time"

	"xos-speedtest/internal/config"
	"xos-speedtest/internal/openclash"
	"xos-speedtest/internal/sandbox"
	"xos-speedtest/internal/tester"
)

func TestExtractProviderAndYAMLDeps(t *testing.T) {
	if got := config.ExtractProvider("【ProviderA】🇯🇵 JP 01"); got != "ProviderA" {
		t.Fatalf("unexpected provider: %q", got)
	}
	if got := config.ExtractProvider("[ProviderB] HK 02"); got != "ProviderB" {
		t.Fatalf("unexpected provider: %q", got)
	}
	if got := config.ExtractProvider("PlainNode"); got != "默认" {
		t.Fatalf("unexpected provider: %q", got)
	}
	if got := config.ExtractRegion("🇭🇰 香港 06 [Home] | 2x"); got != "🇭🇰 香港" {
		t.Fatalf("unexpected region: %q", got)
	}
	if got := config.ExtractRegion("🇯🇵 Japan | 01"); got != "🇯🇵 日本" {
		t.Fatalf("unexpected region: %q", got)
	}
	if got := config.ExtractRegion("🇺🇸 United States | 03"); got != "🇺🇸 美国" {
		t.Fatalf("unexpected region: %q", got)
	}
	// 严格词边界回归：AUS / RUS 不得误判为美国，南非与大小写边界准确识别
	regionCases := map[string]string{
		"[ProviderC] 🇦🇺 AUS 澳洲 01":  "🇦🇺 澳大利亚",
		"[ProviderC] 🇷🇺 RUS 俄罗斯 01": "🇷🇺 俄罗斯",
		"AUS 01":                   "🇦🇺 澳大利亚",
		"RUS 01":                   "🇷🇺 俄罗斯",
		"USA 01":                   "🇺🇸 美国",
		"US-02":                    "🇺🇸 美国",
		"[ProviderB] 🇿🇦 Johannesburg 01": "🇿🇦 南非",
		"Home Node in Cloud":       "🌍 其他地区",
		"IN-01":                    "🇮🇳 印度",
	}
	for input, want := range regionCases {
		if got := config.ExtractRegion(input); got != want {
			t.Fatalf("ExtractRegion(%q) = %q, want %q", input, got, want)
		}
	}

	raw := []byte(`
proxies:
  - name: "relay-front"
    type: trojan
    server: 1.1.1.1
    port: 443
  - name: "【ProviderA】US-Chain"
    type: anytls
    server: 2.2.2.2
    port: 443
    dialer-proxy: "relay-front"
  - name: "unused-node"
    type: trojan
    server: 3.3.3.3
    port: 443
`)
	defs, err := openclash.ExtractProxyDefsFromYAML(raw, []string{"【ProviderA】US-Chain"})
	if err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	if len(defs) != 2 {
		t.Fatalf("expected 2 nodes (target + dialer-proxy), got %d", len(defs))
	}

	sbYAML, err := sandbox.BuildConfigYAML(19001, "tok", 19002, []int{19003, 19004}, defs)
	if err != nil {
		t.Fatalf("build sandbox yaml failed: %v", err)
	}
	text := string(sbYAML)
	if !strings.Contains(text, "enhanced-mode: redir-host") || !strings.Contains(text, "__ST_BW__") {
		t.Fatalf("sandbox yaml missing expected fields:\n%s", text)
	}
}

func TestPlanAndEvaluationReport(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("new store failed: %v", err)
	}

	plan, err := store.CreatePlan(CreatePlanRequest{
		Name:             "2天对比观测",
		Days:             2,
		DelayIntervalMin: 30,
		EnableBandwidth:  true,
		TotalBudgetMB:    300,
	})
	if err != nil {
		t.Fatalf("create plan failed: %v", err)
	}

	// 模拟三时段：闲时(04:00)、白天(14:00)、晚高峰(21:30)
	offTS := time.Date(2026, 12, 18, 4, 0, 0, 0, time.Local).Unix()
	dayTS := time.Date(2026, 12, 18, 14, 0, 0, 0, time.Local).Unix()
	peakTS := time.Date(2026, 12, 18, 21, 30, 0, 0, time.Local).Unix()

	snaps := []tester.RunSnapshot{
		{
			RunID: "r0", Trigger: "plan_slot", PlanID: plan.ID, Period: "offpeak", SourceMode: "openclash",
			StartedAt: offTS, FinishedAt: offTS + 10, TotalNodes: 2, AliveNodes: 2, TotalBytes: 20 * 1024 * 1024,
			Options: tester.RunOptions{EnableDelay: true, EnableSpeed: true},
			Results: []tester.NodeResult{
				{Name: "【ProviderA】🇯🇵 JP01", Provider: "ProviderA", Status: "done", DelayMs: 60, AvgSpeedBps: 26 * 1024 * 1024, PeakSpeedBps: 30 * 1024 * 1024, BytesDownloaded: 12 * 1024 * 1024, TestedAt: offTS},
				{Name: "【ProviderB】🇭🇰 HK01", Provider: "ProviderB", Status: "done", DelayMs: 48, AvgSpeedBps: 20 * 1024 * 1024, PeakSpeedBps: 22 * 1024 * 1024, BytesDownloaded: 8 * 1024 * 1024, TestedAt: offTS},
			},
		},
		{
			RunID: "r1", Trigger: "plan_slot", PlanID: plan.ID, Period: "day", SourceMode: "openclash",
			StartedAt: dayTS, FinishedAt: dayTS + 10, TotalNodes: 2, AliveNodes: 2, TotalBytes: 20 * 1024 * 1024,
			Options: tester.RunOptions{EnableDelay: true, EnableSpeed: true, EnableOpenAI: true},
			Results: []tester.NodeResult{
				{
					Name: "【ProviderA】🇯🇵 JP01", Provider: "ProviderA", Status: "done",
					DelayMs: 65, AvgSpeedBps: 25 * 1024 * 1024, PeakSpeedBps: 30 * 1024 * 1024, BytesDownloaded: 15 * 1024 * 1024,
					IP: &tester.IPInfo{CountryCode: "JP"},
					Unlock: tester.UnlockResult{
						OpenAI:  tester.UnlockItem{Status: "yes", Region: "JP"},
						Gemini:  tester.UnlockItem{Status: "yes", Region: "JP"},
						Netflix: tester.UnlockItem{Status: "yes", Region: "JP"},
						YouTube: tester.UnlockItem{Status: "yes", Region: "JP"},
					},
					TestedAt: dayTS,
				},
				{
					Name: "【ProviderB】🇭🇰 HK01", Provider: "ProviderB", Status: "done",
					DelayMs: 55, AvgSpeedBps: 12 * 1024 * 1024, PeakSpeedBps: 14 * 1024 * 1024, BytesDownloaded: 5 * 1024 * 1024,
					IP:       &tester.IPInfo{CountryCode: "HK"},
					Unlock:   tester.UnlockResult{OpenAI: tester.UnlockItem{Status: "no", Region: "HK"}},
					TestedAt: dayTS,
				},
			},
		},
		{
			RunID: "r2", Trigger: "plan_slot", PlanID: plan.ID, Period: "peak", SourceMode: "openclash",
			StartedAt: peakTS, FinishedAt: peakTS + 10, TotalNodes: 2, AliveNodes: 2, TotalBytes: 12 * 1024 * 1024,
			Options: tester.RunOptions{EnableDelay: true, EnableSpeed: true},
			Results: []tester.NodeResult{
				{Name: "【ProviderA】🇯🇵 JP01", Provider: "ProviderA", Status: "done", DelayMs: 74, AvgSpeedBps: 22 * 1024 * 1024, PeakSpeedBps: 25 * 1024 * 1024, BytesDownloaded: 10 * 1024 * 1024, TestedAt: peakTS},
				{Name: "【ProviderB】🇭🇰 HK01", Provider: "ProviderB", Status: "done", DelayMs: 220, AvgSpeedBps: 2 * 1024 * 1024, PeakSpeedBps: 3 * 1024 * 1024, BytesDownloaded: 2 * 1024 * 1024, TestedAt: peakTS},
				{Name: "🇸🇬 新加坡 04 | 2x", Provider: "ProviderA", Status: "done", DelayMs: 65, AvgSpeedBps: 0, PeakSpeedBps: 0, TestedAt: peakTS},
			},
		},
	}

	for _, s := range snaps {
		if err := store.SaveRun(s, 30); err != nil {
			t.Fatalf("save run failed: %v", err)
		}
	}

	rep, err := store.BuildReport(plan, 0, config.Default().Defaults, true)
	if err != nil {
		t.Fatalf("build report failed: %v", err)
	}
	if rep.TotalNodes != 3 || len(rep.Providers) != 2 {
		t.Fatalf("unexpected report totals: nodes=%d providers=%d", rep.TotalNodes, len(rep.Providers))
	}
	if rep.OffPeak.AvgSpeedBps <= 0 || rep.Day.AvgSpeedBps <= 0 || rep.Peak.AvgSpeedBps <= 0 {
		t.Fatalf("expected all 3 periods to have speed summaries: off=%+v day=%+v peak=%+v", rep.OffPeak, rep.Day, rep.Peak)
	}
	if len(rep.TopOverall) == 0 || rep.TopOverall[0].Name != "【ProviderA】🇯🇵 JP01" || rep.TopOverall[0].Tag != "抗晚高峰主力" {
		t.Fatalf("expected JP01 as 抗晚高峰主力 at top overall, got %+v", rep.TopOverall)
	}
	// 验证未测带宽的低延迟节点不得反超实测高速主力节点，且 Markdown 管道符正确转义
	for _, nr := range rep.AllNodes {
		if nr.Name == "🇸🇬 新加坡 04 | 2x" {
			if nr.Score >= rep.TopOverall[0].Score {
				t.Fatalf("delay-only node score (%.1f) should be lower than bandwidth-tested top node (%.1f)", nr.Score, rep.TopOverall[0].Score)
			}
			if nr.Tag != "仅测延迟" {
				t.Fatalf("expected delay-only tag, got %q", nr.Tag)
			}
		}
	}
	if !strings.Contains(rep.Markdown, `🇸🇬 新加坡 04 \| 2x`) {
		t.Fatalf("expected escaped pipe in markdown table:\n%s", rep.Markdown)
	}
	if len(rep.Warnings) == 0 || rep.Warnings[0].Name != "【ProviderB】🇭🇰 HK01" {
		t.Fatalf("expected HK01 in warnings for peak drop, got %+v", rep.Warnings)
	}
	if !strings.Contains(rep.Markdown, "每日三时段全网汇总对比") || !strings.Contains(rep.Markdown, "服务商三时段横向 PK") {
		t.Fatalf("markdown report missing 3-period sections:\n%s", rep.Markdown)
	}

	// 验证单条删除与已结束计划清理
	if err := store.DeleteRun("r0"); err != nil {
		t.Fatalf("delete run failed: %v", err)
	}
	if len(store.ListRuns(10)) != 2 {
		t.Fatalf("expected 2 runs after delete, got %d", len(store.ListRuns(10)))
	}
	_, _ = store.UpdatePlan(plan.ID, func(p *ObservationPlan) { p.Status = "completed" })
	removed, err := store.ClearFinishedPlans()
	if err != nil || removed != 1 {
		t.Fatalf("expected 1 removed finished plan, got %d err=%v", removed, err)
	}
}
