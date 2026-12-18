package scheduler

import (
	"context"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"xos-speedtest/internal/config"
	"xos-speedtest/internal/openclash"
	"xos-speedtest/internal/storage"
	"xos-speedtest/internal/tester"
)

type Scheduler struct {
	cfgMgr   *config.Manager
	ocClient *openclash.Client
	runner   *tester.Runner
	store    *storage.Store

	mu          sync.Mutex
	lastDelayAt time.Time
	lastBwSlot  map[string]string
	lastUlSlot  map[string]string
	lastPrune   time.Time
	stopCh      chan struct{}
}

func New(cfgMgr *config.Manager, ocClient *openclash.Client, runner *tester.Runner, store *storage.Store) *Scheduler {
	return &Scheduler{
		cfgMgr:     cfgMgr,
		ocClient:   ocClient,
		runner:     runner,
		store:      store,
		lastBwSlot: map[string]string{},
		lastUlSlot: map[string]string{},
		stopCh:     make(chan struct{}),
	}
}

func (s *Scheduler) Start() {
	go s.loop()
}

func (s *Scheduler) Stop() {
	close(s.stopCh)
}

func (s *Scheduler) loop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case now := <-ticker.C:
			s.tick(now)
		}
	}
}

func parseHHMM(hm string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(hm), ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func matchSlotTime(now time.Time, times []string) string {
	hm := now.Format("15:04")
	for _, t := range times {
		if strings.TrimSpace(t) == hm {
			return hm
		}
	}
	return ""
}

func (s *Scheduler) tick(now time.Time) {
	cfg := s.cfgMgr.Get()

	// 每 12 小时自动清理一次超期样本
	if time.Since(s.lastPrune) > 12*time.Hour {
		_ = s.store.PruneOldSamples(cfg.Defaults.RetentionDays)
		s.lastPrune = now
	}

	// 1. 优先检查多天观测计划（每日三时段打卡，到期自动结束并固化汇总报告）
	plans := s.store.ListPlans()
	for _, plan := range plans {
		if plan.Status != "running" {
			continue
		}
		if now.Unix() >= plan.EndAt {
			s.finalizePlan(plan.ID, "completed")
			continue
		}
		if s.runner.IsRunning() {
			return
		}
		if s.tryRunPlanTask(now, plan, cfg) {
			return
		}
	}

	// 2. 常规定时任务（全部受独立开关控制，默认关闭）
	if s.runner.IsRunning() {
		return
	}
	today := now.Format("2006-01-02")
	curPeriod := config.ClassifyPeriod(now.Hour(), cfg.Defaults)

	// 2a. 定时带宽抽样
	if cfg.Schedules.Bandwidth.Enabled {
		if slot := matchSlotTime(now, cfg.Schedules.Bandwidth.Times); slot != "" {
			s.mu.Lock()
			ran := s.lastBwSlot[slot] == today
			s.mu.Unlock()
			if !ran {
				used := s.store.TodayBandwidthBytes()
				budget := int64(cfg.Schedules.Bandwidth.DailyBudgetMB) * 1024 * 1024
				if used < budget {
					s.mu.Lock()
					s.lastBwSlot[slot] = today
					s.mu.Unlock()
					var pickedNodes []string
					bwMode := config.NormalizeSampleMode(cfg.Schedules.Bandwidth.SampleMode, "per_region")
					if bwMode == "all" {
						pickedNodes = s.pickFastestNodes(cfg, cfg.Schedules.Bandwidth.Group, cfg.Schedules.Bandwidth.Provider, cfg.Schedules.Bandwidth.MaxNodes)
					}
					_, err := s.runner.Start(tester.TestRequest{
						SourceMode:       "openclash",
						SampleMode:       bwMode,
						Group:            cfg.Schedules.Bandwidth.Group,
						Provider:         cfg.Schedules.Bandwidth.Provider,
						Nodes:            pickedNodes,
						MaxNodes:         cfg.Schedules.Bandwidth.MaxNodes,
						ExcludeInfoNodes: true,
						EnableDelay:      true,
						SkipDeadNodes:    true,
						EnableSpeed:      true,
						EarlyStopEnable:  cfg.Defaults.EarlyStopEnable,
						SpeedDurationSec: cfg.Schedules.Bandwidth.SpeedDurationSec,
						SpeedMaxBytesMB:  cfg.Schedules.Bandwidth.SpeedMaxBytesMB,
						BudgetBytes:      budget - used,
						Trigger:          "schedule_bw",
						Period:           curPeriod,
					})
					if err != nil {
						log.Printf("schedule bandwidth start failed: %v", err)
					}
					return
				}
			}
		}
	}

	// 2b. 定时解锁巡检
	if cfg.Schedules.Unlock.Enabled {
		if slot := matchSlotTime(now, cfg.Schedules.Unlock.Times); slot != "" {
			s.mu.Lock()
			ran := s.lastUlSlot[slot] == today
			s.mu.Unlock()
			if !ran {
				s.mu.Lock()
				s.lastUlSlot[slot] = today
				s.mu.Unlock()
				_, err := s.runner.Start(tester.TestRequest{
					SourceMode:       "openclash",
					SampleMode:       config.NormalizeSampleMode(cfg.Schedules.Unlock.SampleMode, "per_region"),
					Group:            cfg.Schedules.Unlock.Group,
					Provider:         cfg.Schedules.Unlock.Provider,
					ExcludeInfoNodes: true,
					EnableDelay:      true,
					SkipDeadNodes:    true,
					EnableIP:         cfg.Schedules.Unlock.CheckIP,
					EnableOpenAI:     cfg.Schedules.Unlock.OpenAI,
					EnableGemini:     cfg.Schedules.Unlock.Gemini,
					EnableClaude:     cfg.Schedules.Unlock.Claude,
					EnableNetflix:    cfg.Schedules.Unlock.Netflix,
					EnableYouTube:    cfg.Schedules.Unlock.YouTube,
					Trigger:          "schedule_unlock",
					Period:           curPeriod,
				})
				if err != nil {
					log.Printf("schedule unlock start failed: %v", err)
				}
				return
			}
		}
	}

	// 2c. 定时轻量延迟抽样
	if cfg.Schedules.Delay.Enabled {
		interval := time.Duration(cfg.Schedules.Delay.IntervalMin) * time.Minute
		s.mu.Lock()
		due := s.lastDelayAt.IsZero() || now.Sub(s.lastDelayAt) >= interval
		if due {
			s.lastDelayAt = now
		}
		s.mu.Unlock()
		if due {
			_, err := s.runner.Start(tester.TestRequest{
				SourceMode:       "openclash",
				SampleMode:       config.NormalizeSampleMode(cfg.Schedules.Delay.SampleMode, "all"),
				Group:            cfg.Schedules.Delay.Group,
				Provider:         cfg.Schedules.Delay.Provider,
				ExcludeInfoNodes: true,
				EnableDelay:      true,
				Trigger:          "schedule_delay",
				Period:           curPeriod,
			})
			if err != nil {
				log.Printf("schedule delay start failed: %v", err)
			}
		}
	}
}

func (s *Scheduler) tryRunPlanTask(now time.Time, plan storage.ObservationPlan, cfg config.Config) bool {
	today := now.Format("2006-01-02")
	nowMin := now.Hour()*60 + now.Minute()
	roundsTarget := plan.RoundsPerSlot
	if roundsTarget < 1 {
		roundsTarget = 1
	}

	type slotSpec struct {
		period  string
		enabled bool
		hm      string
	}
	slots := []slotSpec{
		{period: "offpeak", enabled: plan.EnableOffPeak, hm: plan.OffPeakTime},
		{period: "day", enabled: plan.EnableDay, hm: plan.DayTime},
		{period: "peak", enabled: plan.EnablePeak, hm: plan.PeakTime},
	}

	// 1. 每日三时段打卡任务（支持 25 分钟补跑窗口与每时段 1~3 轮防抖连测）
	for _, sl := range slots {
		if !sl.enabled {
			continue
		}
		targetMin, ok := parseHHMM(sl.hm)
		if !ok {
			continue
		}
		// 在触发时刻后的 25 分钟窗口内允许执行/补跑未完成的轮次
		diff := nowMin - targetMin
		if diff < 0 || diff > 25 {
			continue
		}
		key := today + ":" + sl.period
		done := 0
		if plan.SlotRunsDone != nil {
			done = plan.SlotRunsDone[key]
		}
		if done >= roundsTarget {
			continue
		}
		// 若每时段多轮连测，轮次间至少间隔 3 分钟避免瞬时缓存/热效应
		if done > 0 && plan.LastSlotAt != nil {
			if now.Unix()-plan.LastSlotAt[key] < 180 {
				continue
			}
		}

		budget := int64(plan.TotalBudgetMB) * 1024 * 1024
		runSpeed := plan.EnableBandwidth && plan.UsedBytes < budget
		// 解锁巡检每天首次打卡或晚高峰首轮执行一次即可，避免重复浪费探测
		runUnlock := plan.EnableUnlock && done == 0 && (sl.period == "peak" || !plan.EnablePeak)

		planMode := config.NormalizeSampleMode(plan.SampleMode, "per_region")
		req := tester.TestRequest{
			SourceMode:       "openclash",
			SampleMode:       planMode,
			Group:            plan.Group,
			Provider:         plan.Provider,
			ExcludeInfoNodes: true,
			EnableDelay:      true,
			SkipDeadNodes:    true,
			EnableSpeed:      runSpeed,
			EarlyStopEnable:  cfg.Defaults.EarlyStopEnable,
			SpeedDurationSec: plan.BandwidthDurSec,
			SpeedMaxBytesMB:  plan.BandwidthMaxMB,
			EnableIP:         runUnlock,
			EnableOpenAI:     runUnlock,
			EnableGemini:     runUnlock,
			EnableClaude:     runUnlock,
			EnableNetflix:    runUnlock,
			EnableYouTube:    runUnlock,
			Trigger:          "plan_slot",
			PlanID:           plan.ID,
			Period:           sl.period,
		}
		if runSpeed {
			req.BudgetBytes = budget - plan.UsedBytes
			if planMode == "all" && plan.BandwidthMaxNode > 0 {
				if picked := s.pickFastestNodes(cfg, plan.Group, plan.Provider, plan.BandwidthMaxNode); len(picked) > 0 {
					req.Nodes = picked
				}
			}
		}
		// 确认任务成功启动后再扣除该时段轮次计数，避免 OpenClash 临时波动时浪费补跑窗口
		if _, err := s.runner.Start(req); err != nil {
			log.Printf("plan slot start failed: %v", err)
			return false
		}
		_, _ = s.store.UpdatePlan(plan.ID, func(p *storage.ObservationPlan) {
			if p.SlotRunsDone == nil {
				p.SlotRunsDone = map[string]int{}
			}
			if p.LastSlotAt == nil {
				p.LastSlotAt = map[string]int64{}
			}
			p.SlotRunsDone[key] = done + 1
			p.LastSlotAt[key] = now.Unix()
		})
		return true
	}

	// 2. 可选的额外连续高频延迟巡检（默认关闭）
	if plan.EnableContinuousDelay {
		interval := int64(plan.DelayIntervalMin) * 60
		if interval < 300 {
			interval = 1800
		}
		if plan.LastDelayAt == 0 || now.Unix()-plan.LastDelayAt >= interval {
			_, _ = s.store.UpdatePlan(plan.ID, func(p *storage.ObservationPlan) {
				p.LastDelayAt = now.Unix()
			})
			_, err := s.runner.Start(tester.TestRequest{
				SourceMode:       "openclash",
				Group:            plan.Group,
				Provider:         plan.Provider,
				ExcludeInfoNodes: true,
				EnableDelay:      true,
				Trigger:          "plan_delay",
				PlanID:           plan.ID,
				Period:           config.ClassifyPeriod(now.Hour(), cfg.Defaults),
			})
			return err == nil
		}
	}
	return false
}

// TriggerPlanImmediate 创建计划后立即按当前所处时段执行首轮基线测试
func (s *Scheduler) TriggerPlanImmediate(plan *storage.ObservationPlan) {
	if s.runner.IsRunning() {
		return
	}
	cfg := s.cfgMgr.Get()
	curPeriod := config.ClassifyPeriod(time.Now().Hour(), cfg.Defaults)
	budget := int64(plan.TotalBudgetMB) * 1024 * 1024
	runSpeed := plan.EnableBandwidth && plan.UsedBytes < budget
	planMode := config.NormalizeSampleMode(plan.SampleMode, "per_region")
	req := tester.TestRequest{
		SourceMode:       "openclash",
		SampleMode:       planMode,
		Group:            plan.Group,
		Provider:         plan.Provider,
		ExcludeInfoNodes: true,
		EnableDelay:      true,
		SkipDeadNodes:    true,
		EnableSpeed:      runSpeed,
		EarlyStopEnable:  cfg.Defaults.EarlyStopEnable,
		SpeedDurationSec: plan.BandwidthDurSec,
		SpeedMaxBytesMB:  plan.BandwidthMaxMB,
		EnableIP:         plan.EnableUnlock,
		EnableOpenAI:     plan.EnableUnlock,
		EnableGemini:     plan.EnableUnlock,
		EnableClaude:     plan.EnableUnlock,
		EnableNetflix:    plan.EnableUnlock,
		EnableYouTube:    plan.EnableUnlock,
		Trigger:          "plan_slot",
		PlanID:           plan.ID,
		Period:           curPeriod,
	}
	if runSpeed {
		req.BudgetBytes = budget - plan.UsedBytes
		if planMode == "all" && plan.BandwidthMaxNode > 0 {
			if picked := s.pickFastestNodes(cfg, plan.Group, plan.Provider, plan.BandwidthMaxNode); len(picked) > 0 {
				req.Nodes = picked
			}
		}
	}
	_, _ = s.runner.Start(req)
}

func (s *Scheduler) OnRunCompleted(snap tester.RunSnapshot) {
	if snap.PlanID == "" {
		return
	}
	_, _ = s.store.UpdatePlan(snap.PlanID, func(p *storage.ObservationPlan) {
		p.UsedBytes += snap.TotalBytes
		if snap.Trigger == "plan_slot" {
			switch snap.Period {
			case "offpeak":
				p.RoundsOffPeak++
			case "day":
				p.RoundsDay++
			case "peak":
				p.RoundsPeak++
			}
		}
		if snap.Options.EnableDelay {
			p.RoundsDelay++
		}
		if snap.Options.EnableSpeed {
			p.RoundsBandwidth++
		}
		if snap.Options.EnableOpenAI || snap.Options.EnableGemini || snap.Options.EnableNetflix {
			p.RoundsUnlock++
		}
	})
}

func (s *Scheduler) FinalizePlan(planID, status string) (*storage.EvaluationReport, error) {
	return s.finalizePlan(planID, status)
}

func (s *Scheduler) finalizePlan(planID, status string) (*storage.EvaluationReport, error) {
	plan, err := s.store.UpdatePlan(planID, func(p *storage.ObservationPlan) {
		p.Status = status
		p.ReportGenerated = true
	})
	if err != nil {
		return nil, err
	}
	cfg := s.cfgMgr.Get()
	rep, err := s.store.BuildReport(plan, 0, cfg.Defaults, true)
	if err != nil {
		return nil, err
	}
	_ = s.store.SaveReportCache(planID, rep)
	return rep, nil
}

func (s *Scheduler) pickFastestNodes(cfg config.Config, group, provider string, limit int) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	nodes, err := s.ocClient.ResolveGroupNodes(ctx, cfg.OpenClash, group, provider, "", true)
	if err != nil || len(nodes) == 0 {
		return nil
	}
	sort.Slice(nodes, func(i, j int) bool {
		di, dj := nodes[i].LastDelay, nodes[j].LastDelay
		if di <= 0 {
			di = 99999
		}
		if dj <= 0 {
			dj = 99999
		}
		return di < dj
	})
	if limit > 0 && len(nodes) > limit {
		nodes = nodes[:limit]
	}
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.Name
	}
	return out
}
