package switcher

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

const AutoTarget = "__AUTO__"

type SwitchEvent struct {
	TS          int64  `json:"ts"`
	RuleID      string `json:"rule_id"`
	RuleName    string `json:"rule_name"`
	Group       string `json:"group"`
	From        string `json:"from"`
	To          string `json:"to"`
	Action      string `json:"action"` // "boost" | "fallback" | "return" | "manual"
	Reason      string `json:"reason"`
	DryRun      bool   `json:"dry_run"`
	DownBps     int64  `json:"down_bps"`
	DelayMs     int    `json:"delay_ms"`
	ClosedConns int    `json:"closed_conns,omitempty"`
}

type RuleLiveStatus struct {
	RuleID               string `json:"rule_id"`
	Group                string `json:"group"`
	Mode                 string `json:"mode"`
	ActiveSlotLabel      string `json:"active_slot_label,omitempty"`
	ScheduledTarget      string `json:"scheduled_target,omitempty"`
	CurrentTarget        string `json:"current_target"`
	VirtualTarget        string `json:"virtual_target,omitempty"`
	CurrentLeaf          string `json:"current_leaf"`
	GroupDownBps         int64  `json:"group_down_bps"`
	GroupUpBps           int64  `json:"group_up_bps"`
	ActiveConns          int    `json:"active_conns"`
	LastDelayMs          int    `json:"last_delay_ms"`
	HighTrafficStreakSec int    `json:"high_traffic_streak_sec"`
	IdleStreakSec        int    `json:"idle_streak_sec"`
	CongestionStreak     int    `json:"congestion_streak"`
	CooldownLeftSec      int    `json:"cooldown_left_sec"`
	LastSwitchAt         int64  `json:"last_switch_at"`
	StateLabel           string `json:"state_label"`
}

type StatusSnapshot struct {
	Enabled       bool                    `json:"enabled"`
	DryRun        bool                    `json:"dry_run"`
	OpenClashRun  bool                    `json:"openclash_running"`
	TotalDownBps  int64                   `json:"total_down_bps"`
	TotalUpBps    int64                   `json:"total_up_bps"`
	TotalConns    int                     `json:"total_conns"`
	UpdatedAt     int64                   `json:"updated_at"`
	Config        config.SwitcherConfig   `json:"config"`
	RuleStatuses  map[string]RuleLiveStatus `json:"rule_statuses"`
	Events        []SwitchEvent           `json:"events"`
}

type connCounter struct {
	down int64
	up   int64
}

type ruleRuntime struct {
	highStreakSec       float64
	idleStreakSec       float64
	congStreak          int
	lastProbeAt         time.Time
	lastDelayMs         int
	lastSwitchAt        time.Time
	virtualTarget       string
	lastSlotKey         string
	lastScheduledTarget string
	activeSlotLabel     string
	lastGroupDown       int64
	lastGroupUp         int64
	lastActiveConns     int
	lastTarget          string
	lastLeaf            string
	stateLabel          string
}

type Switcher struct {
	cfgMgr     *config.Manager
	ocClient   *openclash.Client
	runner     *tester.Runner
	store      *storage.Store
	eventsPath string

	mu           sync.RWMutex
	prevConns    map[string]connCounter
	prevSampleAt time.Time
	totalDownBps int64
	totalUpBps   int64
	totalConns   int
	ocRunning    bool
	updatedAt    int64
	runtimes     map[string]*ruleRuntime
	events       []SwitchEvent
	stopCh       chan struct{}
}

func New(dataDir string, cfgMgr *config.Manager, ocClient *openclash.Client, runner *tester.Runner, store *storage.Store) *Switcher {
	s := &Switcher{
		cfgMgr:     cfgMgr,
		ocClient:   ocClient,
		runner:     runner,
		store:      store,
		eventsPath: filepath.Join(dataDir, "switch_events.jsonl"),
		prevConns:  map[string]connCounter{},
		runtimes:   map[string]*ruleRuntime{},
		events:     []SwitchEvent{},
		stopCh:     make(chan struct{}),
	}
	s.loadEvents()
	return s
}

func (s *Switcher) Start() {
	go s.loop()
}

func (s *Switcher) Stop() {
	close(s.stopCh)
}

func NewRuleID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "sw-" + hex.EncodeToString(b)
}

func (s *Switcher) loop() {
	ticker := time.NewTicker(2 * time.Second)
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

func (s *Switcher) tick(now time.Time) {
	cfg := s.cfgMgr.Get()
	if !cfg.Switcher.Enabled {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ocInfo, err := s.ocClient.Discover(cfg.OpenClash)
	if err != nil || !ocInfo.OpenClashRun {
		s.mu.Lock()
		s.ocRunning = false
		s.updatedAt = now.Unix()
		s.mu.Unlock()
		return
	}

	connsSnap, err := s.ocClient.GetConnections(ctx, ocInfo)
	if err != nil {
		return
	}
	selections, err := s.ocClient.GetGroupSelections(ctx, ocInfo)
	if err != nil {
		return
	}

	s.mu.Lock()
	dt := now.Sub(s.prevSampleAt).Seconds()
	if s.prevSampleAt.IsZero() || dt <= 0.2 || dt > 30 {
		dt = 2.0
	}
	hasPrev := !s.prevSampleAt.IsZero()
	newConns := make(map[string]connCounter, len(connsSnap.Connections))

	var totalDownDelta, totalUpDelta int64
	groupDownDelta := map[string]int64{}
	groupUpDelta := map[string]int64{}
	groupConnCount := map[string]int{}

	for _, c := range connsSnap.Connections {
		newConns[c.ID] = connCounter{down: c.Download, up: c.Upload}
		isDirect := false
		for _, ch := range c.Chains {
			u := strings.ToUpper(ch)
			if u == "DIRECT" || u == "REJECT" || u == "REJECT-DROP" {
				isDirect = true
				break
			}
		}
		var dDown, dUp int64
		if hasPrev {
			if prev, ok := s.prevConns[c.ID]; ok {
				if c.Download > prev.down {
					dDown = c.Download - prev.down
				}
				if c.Upload > prev.up {
					dUp = c.Upload - prev.up
				}
			} else {
				// 新建立的短连接直接计入其本周期字节（限制异常峰值）
				if c.Download > 0 && c.Download < 200*1024*1024 {
					dDown = c.Download
				}
				if c.Upload > 0 && c.Upload < 200*1024*1024 {
					dUp = c.Upload
				}
			}
		}
		if !isDirect {
			totalDownDelta += dDown
			totalUpDelta += dUp
		}
		seenChain := map[string]bool{}
		for _, ch := range c.Chains {
			if seenChain[ch] {
				continue
			}
			seenChain[ch] = true
			groupConnCount[ch]++
			groupDownDelta[ch] += dDown
			groupUpDelta[ch] += dUp
		}
	}

	s.prevConns = newConns
	s.prevSampleAt = now
	s.ocRunning = true
	s.totalDownBps = int64(float64(totalDownDelta) / dt)
	s.totalUpBps = int64(float64(totalUpDelta) / dt)
	s.totalConns = len(connsSnap.Connections)
	s.updatedAt = now.Unix()
	s.mu.Unlock()

	testingNow := s.runner != nil && s.runner.IsRunning()

	for _, rule := range cfg.Switcher.Rules {
		if !rule.Enabled || rule.Group == "" {
			continue
		}
		sel, ok := selections[rule.Group]
		if !ok || !sel.Selectable {
			continue
		}
		downBps := int64(float64(groupDownDelta[rule.Group]) / dt)
		upBps := int64(float64(groupUpDelta[rule.Group]) / dt)
		activeConns := groupConnCount[rule.Group]

		s.evaluateRule(ctx, now, dt, cfg, ocInfo, rule, sel, downBps, upBps, activeConns, connsSnap.Connections, testingNow)
	}
}

// ParseHHMMMinutes 解析 "HH:MM"，原生支持 "24:00" (1440)
func ParseHHMMMinutes(hm string) (int, bool) {
	s := strings.TrimSpace(hm)
	if s == "24:00" {
		return 1440, true
	}
	parts := strings.Split(s, ":")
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

// MatchTimeRange 判断当前分钟数是否落在 [start, end) 内，原生支持 24:00 及跨午夜时段（如 20:00~01:00）
func MatchTimeRange(nowMin int, startStr, endStr string) bool {
	sMin, ok1 := ParseHHMMMinutes(startStr)
	eMin, ok2 := ParseHHMMMinutes(endStr)
	if !ok1 || !ok2 || sMin == eMin {
		return false
	}
	if sMin < eMin {
		return nowMin >= sMin && nowMin < eMin
	}
	// 跨午夜：例如 20:00 (1200) ~ 01:00 (60)
	return nowMin >= sMin || nowMin < eMin
}

// ResolveScheduledTarget 根据简单/详细自定义时段解析当前应使用的目标节点与时段描述
func ResolveScheduledTarget(rule config.SwitchRule, now time.Time) (target string, slotLabel string, isPeakOrNamed bool) {
	nowMin := now.Hour()*60 + now.Minute()
	if rule.ScheduleMode == "detailed" {
		for _, sl := range rule.DetailedSlots {
			if strings.TrimSpace(sl.Target) == "" {
				continue
			}
			if MatchTimeRange(nowMin, sl.Start, sl.End) {
				lbl := strings.TrimSpace(sl.Label)
				if lbl == "" {
					lbl = fmt.Sprintf("%s~%s", sl.Start, sl.End)
				} else {
					lbl = fmt.Sprintf("%s (%s~%s)", lbl, sl.Start, sl.End)
				}
				return sl.Target, lbl, true
			}
		}
		defTarget := strings.TrimSpace(rule.DetailedDefault)
		if defTarget == "" {
			defTarget = rule.NormalTarget
		}
		return defTarget, "默认兜底时段", false
	}

	// 简单自定义模式：高峰段 + 平时段
	pStart := strings.TrimSpace(rule.SimplePeakStart)
	if pStart == "" {
		pStart = "18:00"
	}
	pEnd := strings.TrimSpace(rule.SimplePeakEnd)
	if pEnd == "" {
		pEnd = "24:00"
	}
	peakTarget := strings.TrimSpace(rule.SimplePeakTarget)
	if peakTarget == "" {
		peakTarget = rule.BoostTarget
	}
	offTarget := strings.TrimSpace(rule.SimpleOffTarget)
	if offTarget == "" {
		offTarget = rule.NormalTarget
	}
	if MatchTimeRange(nowMin, pStart, pEnd) {
		return peakTarget, fmt.Sprintf("高峰段 %s~%s", pStart, pEnd), true
	}
	return offTarget, "平时段", false
}

func (s *Switcher) evaluateRule(
	ctx context.Context,
	now time.Time,
	dt float64,
	cfg config.Config,
	ocInfo *openclash.RuntimeInfo,
	rule config.SwitchRule,
	sel openclash.ProxySelection,
	downBps, upBps int64,
	activeConns int,
	conns []openclash.ConnectionEntry,
	testingNow bool,
) {
	mode := rule.Mode
	if mode == "" {
		mode = "load"
	}

	var schedTarget, schedLabel string
	var schedIsPeak bool
	if mode == "schedule" || mode == "hybrid" {
		schedTarget, schedLabel, schedIsPeak = ResolveScheduledTarget(rule, now)
	}

	s.mu.Lock()
	rt, ok := s.runtimes[rule.ID]
	if !ok {
		rt = &ruleRuntime{stateLabel: "观测中"}
		s.runtimes[rule.ID] = rt
	}
	rt.lastGroupDown = downBps
	rt.lastGroupUp = upBps
	rt.lastActiveConns = activeConns
	rt.lastTarget = sel.Now
	rt.lastLeaf = sel.LeafNode
	rt.activeSlotLabel = schedLabel
	if !cfg.Switcher.DryRun || rt.virtualTarget == "" {
		rt.virtualTarget = sel.Now
	}
	effectiveTarget := sel.Now
	if cfg.Switcher.DryRun {
		effectiveTarget = rt.virtualTarget
	}

	// 纯按时间模式只在开启了断流急救时才发延迟探针；负载/混合模式照常按需探针
	needProbe := false
	probeInterval := time.Duration(cfg.Switcher.ProbeIntervalS) * time.Second
	wantLoadProbe := mode != "schedule" && rule.TriggerOnCongestion && downBps >= int64(rule.CongestionMinKBps)*1024
	if !testingNow && (rule.TriggerOnOutage || wantLoadProbe) {
		if rt.lastProbeAt.IsZero() || now.Sub(rt.lastProbeAt) >= probeInterval {
			needProbe = true
			rt.lastProbeAt = now
		}
	}
	s.mu.Unlock()

	if testingNow {
		s.mu.Lock()
		rt.stateLabel = "测速进行中（暂缓自动切流）"
		s.mu.Unlock()
		return
	}

	// 1. 按需发一次轻量延迟探针（不持锁且使用独立超时，不与主 tick 5s 超时冲突）
	probed := false
	probedDelay := 0
	if needProbe && sel.LeafNode != "" {
		pCtx, pCancel := context.WithTimeout(context.Background(), time.Duration(cfg.Defaults.DelayTimeoutMs+1500)*time.Millisecond)
		d, err := s.ocClient.TestDelay(pCtx, ocInfo, sel.LeafNode, cfg.Defaults.DelayURL, cfg.Defaults.DelayTimeoutMs)
		pCancel()
		probed = true
		if err != nil || d <= 0 {
			probedDelay = -1
		} else {
			probedDelay = d
		}
	}

	s.mu.Lock()
	if probed {
		rt.lastDelayMs = probedDelay
		isOutage := probedDelay <= 0 && rule.TriggerOnOutage
		isCongested := mode != "schedule" && probedDelay > rule.CongestionDelayMs && rule.TriggerOnCongestion && downBps >= int64(rule.CongestionMinKBps)*1024
		if isOutage || isCongested {
			rt.congStreak++
		} else {
			rt.congStreak = 0
		}
	}

	// 更新高流量 / 闲置连续计时器（供 load 与 hybrid 模式使用）
	highThreshold := int64(rule.HighTrafficKBps) * 1024
	if mode != "schedule" && rule.TriggerOnHighTraffic && downBps >= highThreshold {
		rt.highStreakSec += dt
	} else {
		rt.highStreakSec = 0
	}

	idleThreshold := int64(rule.ReturnBelowKBps) * 1024
	if downBps <= idleThreshold {
		rt.idleStreakSec += dt
	} else {
		rt.idleStreakSec = 0
	}

	inPeak := config.ClassifyPeriod(now.Hour(), cfg.Defaults) == "peak"
	cooldownDur := time.Duration(rule.CooldownMin) * time.Minute
	inCooldown := !rt.lastSwitchAt.IsZero() && now.Sub(rt.lastSwitchAt) < cooldownDur

	congFailNeed := rule.CongestionFailCount
	if congFailNeed < 1 {
		congFailNeed = 2
	}
	congTriggered := ((mode != "schedule" && rule.TriggerOnCongestion) || rule.TriggerOnOutage) && rt.congStreak >= congFailNeed

	var targetToSwitch, action, reason string
	forceBypassCooldown := probed && probedDelay <= 0 && rule.TriggerOnOutage && rt.congStreak >= congFailNeed

	// 2. 分模式决策
	switch mode {
	case "schedule":
		// 纯按时间定时切换：进入新时段或修改了时段目标时触发一次（不与用户手动临时切换打架）
		slotChanged := rt.lastSlotKey != schedLabel || rt.lastScheduledTarget != schedTarget
		if slotChanged {
			rt.lastSlotKey = schedLabel
			rt.lastScheduledTarget = schedTarget
			if schedTarget != "" && effectiveTarget != schedTarget {
				targetToSwitch = schedTarget
				action = "schedule"
				reason = fmt.Sprintf("到达定时时段（%s）→ 自动切换", schedLabel)
			}
		} else if forceBypassCooldown && rule.FallbackTarget != "" && effectiveTarget != rule.FallbackTarget {
			targetToSwitch = rule.FallbackTarget
			action = "fallback"
			reason = fmt.Sprintf("定时节点 %s 连续 %d 次超时 → 急救切至兜底档", sel.LeafNode, rt.congStreak)
		}

	case "hybrid":
		// 时间 + 负载双引擎：
		// - 进入新定时时段时优先切到该时段基准目标（避免高峰段被误回切）
		// - 平时段支持高流量/拥堵自动升舱与闲时回切；高峰段支持拥堵/断流切兜底
		slotChanged := rt.lastSlotKey != schedLabel || rt.lastScheduledTarget != schedTarget
		if slotChanged {
			rt.lastSlotKey = schedLabel
			rt.lastScheduledTarget = schedTarget
			if schedTarget != "" && effectiveTarget != schedTarget {
				// 若从高峰进入平时段且当前正在高负载下载中，暂缓回切等下载空闲后再回切
				if !schedIsPeak && rule.TriggerOnHighTraffic && downBps >= highThreshold {
					// 保持当前高速节点，待后续闲置回切接管
				} else {
					targetToSwitch = schedTarget
					action = "schedule"
					reason = fmt.Sprintf("定时切换（%s）→ 基准目标", schedLabel)
				}
			}
		}
		if targetToSwitch == "" && (!inCooldown || forceBypassCooldown) {
			boostTarget := rule.BoostTarget
			if boostTarget == "" {
				boostTarget = rule.SimplePeakTarget
			}
			normalTarget := schedTarget
			if normalTarget == "" {
				normalTarget = rule.NormalTarget
			}
			if schedIsPeak {
				// 高峰段内：若当前高峰节点故障/拥堵且配置了兜底档，切兜底档
				if congTriggered && rule.FallbackTarget != "" && effectiveTarget != rule.FallbackTarget {
					targetToSwitch = rule.FallbackTarget
					action = "fallback"
					reason = fmt.Sprintf("高峰时段节点拥堵/超时（延迟 %dms 连续 %d 次）→ 切至兜底档", rt.lastDelayMs, rt.congStreak)
				}
			} else {
				// 平时段内：高流量或拥堵时自动升舱，闲置后自动回切平时段目标
				if effectiveTarget == normalTarget {
					if rule.TriggerOnHighTraffic && rt.highStreakSec >= float64(rule.HighTrafficHoldSec) && boostTarget != "" && boostTarget != effectiveTarget {
						targetToSwitch = boostTarget
						action = "boost"
						reason = fmt.Sprintf("平时段突发高负载（下行 %s 持续 %d 秒）→ 临时升舱", formatBps(downBps), int(rt.highStreakSec))
					} else if congTriggered && boostTarget != "" && boostTarget != effectiveTarget {
						targetToSwitch = boostTarget
						action = "boost"
						reason = fmt.Sprintf("平时段带载拥堵/超时（连续 %d 次）→ 临时升舱", rt.congStreak)
					}
				} else {
					if congTriggered && rule.FallbackTarget != "" && effectiveTarget != rule.FallbackTarget {
						targetToSwitch = rule.FallbackTarget
						action = "fallback"
						reason = fmt.Sprintf("高速档拥堵/超时（连续 %d 次）→ 切至兜底档", rt.congStreak)
					} else if rule.AutoReturnEnable && rt.idleStreakSec >= float64(rule.ReturnIdleMin*60) && normalTarget != "" && effectiveTarget != normalTarget {
						targetToSwitch = normalTarget
						action = "return"
						reason = fmt.Sprintf("平时段低流量持续 %d 分钟 → 平滑回切平时段目标", rule.ReturnIdleMin)
					}
				}
			}
		}

	default:
		// 纯按负载模式 ("load")
		if !inCooldown || forceBypassCooldown {
			switch effectiveTarget {
			case rule.NormalTarget:
				if rule.TriggerOnPeakHours && inPeak && rule.BoostTarget != "" && rule.BoostTarget != effectiveTarget {
					targetToSwitch = rule.BoostTarget
					action = "boost"
					reason = "进入晚高峰时段，自动切至高速档"
				} else if rule.TriggerOnHighTraffic && rt.highStreakSec >= float64(rule.HighTrafficHoldSec) && rule.BoostTarget != "" && rule.BoostTarget != effectiveTarget {
					targetToSwitch = rule.BoostTarget
					action = "boost"
					reason = fmt.Sprintf("下行持续 %s 达 %d 秒（阈值 %d KB/s）→ 自动升舱", formatBps(downBps), int(rt.highStreakSec), rule.HighTrafficKBps)
				} else if congTriggered && rule.BoostTarget != "" && rule.BoostTarget != effectiveTarget {
					targetToSwitch = rule.BoostTarget
					action = "boost"
					if rt.lastDelayMs <= 0 {
						reason = fmt.Sprintf("当前节点 %s 连续 %d 次延迟超时 → 故障切换至高速档", sel.LeafNode, rt.congStreak)
					} else {
						reason = fmt.Sprintf("带载拥堵（下行 %s，延迟飙至 %dms 连续 %d 次）→ 自动升舱", formatBps(downBps), rt.lastDelayMs, rt.congStreak)
					}
				}

			case rule.BoostTarget:
				if congTriggered && rule.FallbackTarget != "" && rule.FallbackTarget != effectiveTarget {
					targetToSwitch = rule.FallbackTarget
					action = "fallback"
					if rt.lastDelayMs <= 0 {
						reason = fmt.Sprintf("高速档节点 %s 连续 %d 次超时 → 切换至兜底档", sel.LeafNode, rt.congStreak)
					} else {
						reason = fmt.Sprintf("高速档带载拥堵（延迟 %dms 连续 %d 次）→ 切换至兜底档", rt.lastDelayMs, rt.congStreak)
					}
				} else if rule.AutoReturnEnable && !(rule.TriggerOnPeakHours && inPeak) &&
					rt.idleStreakSec >= float64(rule.ReturnIdleMin*60) &&
					rule.NormalTarget != "" && rule.NormalTarget != effectiveTarget {
					targetToSwitch = rule.NormalTarget
					action = "return"
					reason = fmt.Sprintf("低流量持续 %d 分钟（< %d KB/s）→ 平滑回切日常省流档", rule.ReturnIdleMin, rule.ReturnBelowKBps)
				}

			default:
				if congTriggered && rule.BoostTarget != "" && rule.BoostTarget != effectiveTarget {
					targetToSwitch = rule.BoostTarget
					action = "boost"
					reason = fmt.Sprintf("当前节点连续 %d 次超时/拥堵 → 切回高速档", rt.congStreak)
				} else if rule.AutoReturnEnable && !(rule.TriggerOnPeakHours && inPeak) &&
					rt.idleStreakSec >= float64(rule.ReturnIdleMin*60) &&
					rule.NormalTarget != "" && rule.NormalTarget != effectiveTarget {
					targetToSwitch = rule.NormalTarget
					action = "return"
					reason = fmt.Sprintf("低流量持续 %d 分钟 → 回切日常省流档", rule.ReturnIdleMin)
				}
			}
		}
	}

	// 更新界面友好状态文案
	if targetToSwitch == "" {
		if mode == "schedule" {
			rt.stateLabel = fmt.Sprintf("定时运行中（%s）", schedLabel)
		} else if inCooldown {
			left := int(cooldownDur.Seconds() - now.Sub(rt.lastSwitchAt).Seconds())
			if left < 0 {
				left = 0
			}
			rt.stateLabel = fmt.Sprintf("冷却中 (%dm%ds)", left/60, left%60)
		} else if mode == "hybrid" && schedIsPeak {
			rt.stateLabel = fmt.Sprintf("定时高峰驻留（%s）", schedLabel)
		} else if effectiveTarget == rule.FallbackTarget && rule.FallbackTarget != "" {
			rt.stateLabel = "兜底档运行中"
		} else if effectiveTarget == rule.BoostTarget || (rule.BoostTarget == AutoTarget && effectiveTarget != rule.NormalTarget) {
			if rule.AutoReturnEnable && rt.idleStreakSec >= 10 {
				rt.stateLabel = fmt.Sprintf("高速档运行（闲置 %d/%d 分）", int(rt.idleStreakSec)/60, rule.ReturnIdleMin)
			} else {
				rt.stateLabel = "高速档运行中"
			}
		} else if rt.highStreakSec > 0 {
			rt.stateLabel = fmt.Sprintf("高负载确认中 (%d/%ds)", int(rt.highStreakSec), rule.HighTrafficHoldSec)
		} else if mode == "hybrid" {
			rt.stateLabel = fmt.Sprintf("平时段运行中（%s）", schedLabel)
		} else {
			rt.stateLabel = "日常省流运行中"
		}
		if cfg.Switcher.DryRun {
			rt.stateLabel = "[演练] " + rt.stateLabel
		}
		s.mu.Unlock()
		return
	}

	delaySnap := rt.lastDelayMs
	s.mu.Unlock()

	// 1. 若目标为 __AUTO__，使用独立超时上下文（8s）结合近 7 天实测速度与分批实时探活选出最快可用项
	actualTarget := targetToSwitch
	if actualTarget == AutoTarget {
		var excludes []string
		// 仅在负载升舱/故障兜底时排除当前卡顿项；定时进入高峰段时允许保留已在用的最快项
		if action != "schedule" {
			excludes = append(excludes, effectiveTarget)
		}
		if action == "boost" && rule.NormalTarget != "" {
			excludes = append(excludes, rule.NormalTarget)
		}
		if action == "fallback" && rule.BoostTarget != "" && rule.BoostTarget != AutoTarget {
			excludes = append(excludes, rule.BoostTarget)
		}
		pickCtx, pickCancel := context.WithTimeout(context.Background(), 9*time.Second)
		picked, pickDesc, err := s.pickBestTarget(pickCtx, ocInfo, cfg, rule.Group, excludes)
		pickCancel()
		if err != nil {
			s.mu.Lock()
			rt.stateLabel = "自动优选失败: " + err.Error()
			s.mu.Unlock()
			return
		}
		if picked == effectiveTarget {
			s.mu.Lock()
			rt.stateLabel = fmt.Sprintf("已是自动优选最快项 (%s)", picked)
			s.mu.Unlock()
			return
		}
		actualTarget = picked
		reason = reason + "（自动优选：" + pickDesc + "）"
	}

	// 执行切换（或演练记录）
	closedCount := 0
	if !cfg.Switcher.DryRun {
		swCtx, swCancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := s.ocClient.SelectDirect(swCtx, ocInfo, rule.Group, actualTarget)
		swCancel()
		if err != nil {
			s.mu.Lock()
			rt.stateLabel = "切换失败: " + err.Error()
			s.mu.Unlock()
			return
		}
		if action == "boost" && rule.CloseHeavyConnsOnBoost {
			minBytes := int64(rule.HeavyConnMinMB) * 1024 * 1024
			for _, c := range conns {
				if c.Download < minBytes {
					continue
				}
				for _, ch := range c.Chains {
					if ch == rule.Group {
						cCtx, cCancel := context.WithTimeout(context.Background(), 3*time.Second)
						if s.ocClient.CloseConnection(cCtx, ocInfo, c.ID) == nil {
							closedCount++
						}
						cCancel()
						break
					}
				}
			}
		}
	}

	ev := SwitchEvent{
		TS:          now.Unix(),
		RuleID:      rule.ID,
		RuleName:    rule.Name,
		Group:       rule.Group,
		From:        effectiveTarget,
		To:          actualTarget,
		Action:      action,
		Reason:      reason,
		DryRun:      cfg.Switcher.DryRun,
		DownBps:     downBps,
		DelayMs:     delaySnap,
		ClosedConns: closedCount,
	}

	s.mu.Lock()
	rt.lastSwitchAt = now
	rt.highStreakSec = 0
	rt.idleStreakSec = 0
	rt.congStreak = 0
	rt.virtualTarget = actualTarget
	if !cfg.Switcher.DryRun {
		rt.lastTarget = actualTarget
	}
	rt.stateLabel = "已切至 " + actualTarget
	if cfg.Switcher.DryRun {
		rt.stateLabel = "[演练] 模拟切至 " + actualTarget
	}
	s.mu.Unlock()

	s.appendEvent(ev)
}

type autoCandidate struct {
	Option   string
	LeafNode string
	SpeedBps int64
	DelayMs  int
}

func isSkipAutoOption(name string) bool {
	u := strings.ToUpper(strings.TrimSpace(name))
	switch u {
	case "", "DIRECT", "REJECT", "REJECT-DROP", "PASS", "PASS-RULE", "COMPATIBLE", "GLOBAL":
		return true
	}
	return strings.Contains(name, "订阅信息")
}

// buildNodeSpeedMap 读取近 7 天测速样本，构建各节点历史速度评分表（优先晚高峰均速，次选全天均速）
func (s *Switcher) buildNodeSpeedMap() map[string]int64 {
	out := map[string]int64{}
	if s.store == nil {
		return out
	}
	since := time.Now().AddDate(0, 0, -7).Unix()
	samples, err := s.store.ReadSamples(since, "")
	if err != nil || len(samples) == 0 {
		return out
	}
	type agg struct {
		allSum, allCnt   int64
		peakSum, peakCnt int64
	}
	m := map[string]*agg{}
	for _, rec := range samples {
		if rec.AvgBps <= 0 {
			continue
		}
		a, ok := m[rec.Node]
		if !ok {
			a = &agg{}
			m[rec.Node] = a
		}
		a.allSum += rec.AvgBps
		a.allCnt++
		if rec.Period == "peak" {
			a.peakSum += rec.AvgBps
			a.peakCnt++
		}
	}
	for name, a := range m {
		if a.peakCnt > 0 {
			out[name] = a.peakSum / a.peakCnt
		} else if a.allCnt > 0 {
			out[name] = a.allSum / a.allCnt
		}
	}
	return out
}

// rankCandidates 按历史实测下载速度降序排列候选可选项
func rankCandidates(options []string, selections map[string]openclash.ProxySelection, nodeSpeeds map[string]int64, excludes []string) []autoCandidate {
	exMap := map[string]bool{}
	for _, ex := range excludes {
		if ex != "" {
			exMap[ex] = true
		}
	}

	var list []autoCandidate
	collect := func(ignoreExcludes bool) {
		list = nil
		for _, opt := range options {
			if isSkipAutoOption(opt) {
				continue
			}
			if !ignoreExcludes && exMap[opt] {
				continue
			}
			leaf := opt
			var speed int64
			if sub, ok := selections[opt]; ok {
				if sub.LeafNode != "" {
					leaf = sub.LeafNode
				}
				// 优先取当前子组落地节点的速度，若无记录再取子组内已测节点最高速作为该组速度参考
				speed = nodeSpeeds[leaf]
				if speed == 0 {
					for _, member := range sub.All {
						if ms := nodeSpeeds[member]; ms > speed {
							speed = ms
						}
					}
				}
			} else {
				speed = nodeSpeeds[opt]
			}
			list = append(list, autoCandidate{
				Option:   opt,
				LeafNode: leaf,
				SpeedBps: speed,
			})
		}
	}
	collect(false)
	if len(list) == 0 {
		collect(true)
	}

	sort.SliceStable(list, func(i, j int) bool {
		return list[i].SpeedBps > list[j].SpeedBps
	})
	return list
}

// pickBestTarget 自动选择：从策略组可选项中按实测速度降序 + 并发实时探活挑出最快可用项
func (s *Switcher) pickBestTarget(ctx context.Context, ocInfo *openclash.RuntimeInfo, cfg config.Config, groupName string, excludes []string) (string, string, error) {
	if ocInfo == nil || !ocInfo.OpenClashRun {
		return "", "", errors.New("OpenClash 未运行")
	}
	selections, err := s.ocClient.GetGroupSelections(ctx, ocInfo)
	if err != nil {
		return "", "", err
	}
	groupSel, ok := selections[groupName]
	if !ok || !groupSel.Selectable {
		return "", "", fmt.Errorf("未找到可切换策略组 %s", groupName)
	}

	nodeSpeeds := s.buildNodeSpeedMap()
	cands := rankCandidates(groupSel.All, selections, nodeSpeeds, excludes)
	if len(cands) == 0 {
		return "", "", errors.New("没有可用的候选切换项")
	}

	// 分批并发实时探活全部候选（最多 32 个，每批 8 并发），
	// 防止前 10 个刚好都是整家离线机场时漏掉排在后面的可用机场！
	maxProbe := len(cands)
	if maxProbe > 32 {
		maxProbe = 32
	}
	const batch = 8
	for start := 0; start < maxProbe; start += batch {
		end := start + batch
		if end > maxProbe {
			end = maxProbe
		}
		var wg sync.WaitGroup
		for i := start; i < end; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				targetNode := cands[idx].LeafNode
				if targetNode == "" {
					targetNode = cands[idx].Option
				}
				d, err := s.ocClient.TestDelay(ctx, ocInfo, targetNode, cfg.Defaults.DelayURL, 2500)
				if err == nil && d > 0 {
					cands[idx].DelayMs = d
				}
			}(i)
		}
		wg.Wait()

		// 若本批已命中带历史实测速度的在线项，由于整体已按速度降序排列，直接返回最快项！
		for i := start; i < end; i++ {
			if cands[i].SpeedBps > 0 && cands[i].DelayMs > 0 {
				return cands[i].Option, fmt.Sprintf("实测均速 %s · 实时延迟 %dms", formatBps(cands[i].SpeedBps), cands[i].DelayMs), nil
			}
		}
	}

	// 2. 若无带历史速度的在线候选，则从全部已探活候选中选实时延迟最低的在线项
	bestIdx := -1
	for i := 0; i < maxProbe; i++ {
		if cands[i].DelayMs > 0 {
			if bestIdx < 0 || cands[i].DelayMs < cands[bestIdx].DelayMs {
				bestIdx = i
			}
		}
	}
	if bestIdx >= 0 {
		return cands[bestIdx].Option, fmt.Sprintf("实时延迟最优 %dms（暂缺历史带宽记录）", cands[bestIdx].DelayMs), nil
	}
	return "", "", errors.New("全部候选实时探活超时，暂不切换")
}

// ManualSwitch 手动一键在规则的日常/高速/兜底档之间执行真实 API 切换（零文件修改）
func (s *Switcher) ManualSwitch(ctx context.Context, ruleID, targetMode string) (*SwitchEvent, error) {
	cfg := s.cfgMgr.Get()
	var rule *config.SwitchRule
	for i := range cfg.Switcher.Rules {
		if cfg.Switcher.Rules[i].ID == ruleID {
			r := cfg.Switcher.Rules[i]
			rule = &r
			break
		}
	}
	if rule == nil {
		return nil, errors.New("未找到对应规则")
	}

	target := ""
	label := ""
	switch targetMode {
	case "normal":
		target = rule.NormalTarget
		if target == "" {
			target = rule.SimpleOffTarget
		}
		label = "平时/日常档"
	case "boost":
		target = rule.BoostTarget
		if target == "" {
			target = rule.SimplePeakTarget
		}
		label = "高峰/高速档"
	case "fallback":
		target = rule.FallbackTarget
		label = "兜底档"
	default:
		return nil, errors.New("无效的切换档位")
	}
	if target == "" {
		return nil, fmt.Errorf("规则未配置%s目标", label)
	}

	ocInfo, err := s.ocClient.Discover(cfg.OpenClash)
	if err != nil || !ocInfo.OpenClashRun {
		return nil, errors.New("OpenClash 未运行")
	}
	sels, _ := s.ocClient.GetGroupSelections(ctx, ocInfo)
	fromTarget := ""
	if sel, ok := sels[rule.Group]; ok {
		fromTarget = sel.Now
	}

	reason := "手动一键切换至" + label
	if target == AutoTarget {
		picked, pickDesc, pickErr := s.pickBestTarget(ctx, ocInfo, cfg, rule.Group, []string{fromTarget})
		if pickErr != nil {
			return nil, fmt.Errorf("自动优选失败: %w", pickErr)
		}
		target = picked
		reason = fmt.Sprintf("手动触发%s自动优选（%s）", label, pickDesc)
	}

	if err := s.ocClient.SelectDirect(ctx, ocInfo, rule.Group, target); err != nil {
		return nil, err
	}

	now := time.Now()
	ev := SwitchEvent{
		TS:       now.Unix(),
		RuleID:   rule.ID,
		RuleName: rule.Name,
		Group:    rule.Group,
		From:     fromTarget,
		To:       target,
		Action:   "manual",
		Reason:   reason,
		DryRun:   false,
	}

	s.mu.Lock()
	rt, ok := s.runtimes[rule.ID]
	if !ok {
		rt = &ruleRuntime{}
		s.runtimes[rule.ID] = rt
	}
	rt.lastSwitchAt = now
	rt.lastTarget = target
	rt.virtualTarget = target
	rt.highStreakSec = 0
	rt.idleStreakSec = 0
	rt.congStreak = 0
	rt.stateLabel = "已手动切至 " + target
	s.mu.Unlock()

	s.appendEvent(ev)
	return &ev, nil
}

func (s *Switcher) Status(ctx context.Context) StatusSnapshot {
	cfg := s.cfgMgr.Get()

	// 若模块关闭或刚启动尚未完成首次 tick，主动读取一次实时状态防止前端首屏误显未连接
	s.mu.RLock()
	needInitialProbe := !cfg.Switcher.Enabled || s.updatedAt == 0
	s.mu.RUnlock()

	liveSels := map[string]openclash.ProxySelection{}
	ocRun := false
	if needInitialProbe {
		if ocInfo, err := s.ocClient.Discover(cfg.OpenClash); err == nil && ocInfo.OpenClashRun {
			ocRun = true
			if sels, err := s.ocClient.GetGroupSelections(ctx, ocInfo); err == nil {
				liveSels = sels
			}
		}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	out := StatusSnapshot{
		Enabled:      cfg.Switcher.Enabled,
		DryRun:       cfg.Switcher.DryRun,
		OpenClashRun: s.ocRunning || ocRun,
		TotalDownBps: s.totalDownBps,
		TotalUpBps:   s.totalUpBps,
		TotalConns:   s.totalConns,
		UpdatedAt:    s.updatedAt,
		Config:       cfg.Switcher,
		RuleStatuses: make(map[string]RuleLiveStatus, len(cfg.Switcher.Rules)),
		Events:       make([]SwitchEvent, 0, len(s.events)),
	}

	now := time.Now()
	for _, r := range cfg.Switcher.Rules {
		st := RuleLiveStatus{
			RuleID:     r.ID,
			Group:      r.Group,
			Mode:       r.Mode,
			StateLabel: "未启用",
		}
		if r.Mode == "schedule" || r.Mode == "hybrid" {
			t, lbl, _ := ResolveScheduledTarget(r, now)
			st.ScheduledTarget = t
			st.ActiveSlotLabel = lbl
		}
		if sel, ok := liveSels[r.Group]; ok {
			st.CurrentTarget = sel.Now
			st.CurrentLeaf = sel.LeafNode
		}
		if rt, ok := s.runtimes[r.ID]; ok && cfg.Switcher.Enabled {
			st.CurrentTarget = rt.lastTarget
			st.VirtualTarget = rt.virtualTarget
			st.CurrentLeaf = rt.lastLeaf
			if rt.activeSlotLabel != "" {
				st.ActiveSlotLabel = rt.activeSlotLabel
			}
			st.GroupDownBps = rt.lastGroupDown
			st.GroupUpBps = rt.lastGroupUp
			st.ActiveConns = rt.lastActiveConns
			st.LastDelayMs = rt.lastDelayMs
			st.HighTrafficStreakSec = int(rt.highStreakSec)
			st.IdleStreakSec = int(rt.idleStreakSec)
			st.CongestionStreak = rt.congStreak
			st.StateLabel = rt.stateLabel
			if !rt.lastSwitchAt.IsZero() {
				st.LastSwitchAt = rt.lastSwitchAt.Unix()
				left := int(time.Duration(r.CooldownMin)*time.Minute - now.Sub(rt.lastSwitchAt)) / int(time.Second)
				if left > 0 {
					st.CooldownLeftSec = left
				}
			}
		}
		// 若守护进程重启后尚未发生新的内存切换，从历史切流日志恢复该规则最近一次切换时间（绝不输出负零值时间戳）
		if st.LastSwitchAt == 0 {
			for i := len(s.events) - 1; i >= 0; i-- {
				if s.events[i].RuleID == r.ID && s.events[i].TS > 0 {
					st.LastSwitchAt = s.events[i].TS
					break
				}
			}
		}
		out.RuleStatuses[r.ID] = st
	}

	// 最新事件排在最前
	for i := len(s.events) - 1; i >= 0; i-- {
		out.Events = append(out.Events, s.events[i])
	}
	return out
}

func (s *Switcher) ClearEvents() error {
	s.mu.Lock()
	s.events = []SwitchEvent{}
	s.mu.Unlock()
	_ = os.Remove(s.eventsPath)
	return nil
}

func (s *Switcher) loadEvents() {
	f, err := os.Open(s.eventsPath)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	var list []SwitchEvent
	for sc.Scan() {
		var ev SwitchEvent
		if json.Unmarshal(sc.Bytes(), &ev) == nil {
			list = append(list, ev)
		}
	}
	if len(list) > 300 {
		list = list[len(list)-300:]
	}
	s.events = list
}

func (s *Switcher) appendEvent(ev SwitchEvent) {
	s.mu.Lock()
	s.events = append(s.events, ev)
	if len(s.events) > 300 {
		s.events = s.events[len(s.events)-300:]
	}
	snapshot := append([]SwitchEvent(nil), s.events...)
	s.mu.Unlock()

	tmp := s.eventsPath + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	w := bufio.NewWriter(f)
	for _, item := range snapshot {
		b, _ := json.Marshal(item)
		_, _ = w.Write(b)
		_ = w.WriteByte('\n')
	}
	_ = w.Flush()
	_ = f.Close()
	_ = os.Rename(tmp, s.eventsPath)
}

func formatBps(bps int64) string {
	if bps >= 1024*1024 {
		return fmt.Sprintf("%.2f MB/s", float64(bps)/(1024*1024))
	}
	return fmt.Sprintf("%.0f KB/s", float64(bps)/1024)
}
