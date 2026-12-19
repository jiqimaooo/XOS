package switcher

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"xos-speedtest/internal/config"
	"xos-speedtest/internal/openclash"
	"xos-speedtest/internal/sandbox"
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
	BaselineDelayMs      int    `json:"baseline_delay_ms"`
	HighTrafficStreakSec int    `json:"high_traffic_streak_sec"`
	StallStreakSec       int    `json:"stall_streak_sec"`
	IdleStreakSec        int    `json:"idle_streak_sec"`
	CongestionStreak     int    `json:"congestion_streak"`
	CooldownLeftSec      int    `json:"cooldown_left_sec"`
	LastSwitchAt         int64  `json:"last_switch_at"`
	LastVerifySpeedBps   int64  `json:"last_verify_speed_bps,omitempty"`
	LastVerifyNote       string `json:"last_verify_note,omitempty"`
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

type connSample struct {
	ID        string
	Host      string
	TotalDown int64
	DeltaDown int64
	DownBps   int64
}

type connStallTrack struct {
	host        string
	starveSec   float64
	windowBytes int64
	lastDownBps int64
	idleTicks   int
}

type ruleRuntime struct {
	highStreakSec       float64
	idleStreakSec       float64
	stallStreakSec      float64
	congStreak          int
	lastProbeAt         time.Time
	lastDelayMs         int
	baselineLeaf        string
	baselineDelayMs     float64
	baselineSamples     int
	lastBaselineAt      time.Time
	trackedConns        map[string]*connStallTrack
	verifySuppressUntil time.Time
	lastVerifySpeedBps  int64
	lastVerifyNote      string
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
	runDir     string

	// 可替换探针钩子（生产走真实接口与单节点零干扰沙箱，单元测试可确定性注入）
	delayProbeFn  func(ctx context.Context, ocInfo *openclash.RuntimeInfo, node, delayURL string, timeoutMs int) (int, error)
	verifySpeedFn func(ctx context.Context, cfg config.Config, leafNode string, minGuaranteedBps int64) (int64, error)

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
		runDir:     config.DefaultRunDir,
		prevConns:  map[string]connCounter{},
		runtimes:   map[string]*ruleRuntime{},
		events:     []SwitchEvent{},
		stopCh:     make(chan struct{}),
	}
	s.delayProbeFn = s.ocClient.TestDelay
	s.verifySpeedFn = s.defaultVerifyNodeSpeed
	s.loadEvents()
	return s
}

func (s *Switcher) SetRunDir(dir string) {
	if strings.TrimSpace(dir) != "" {
		s.mu.Lock()
		s.runDir = dir
		s.mu.Unlock()
	}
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
	groupConnSamples := map[string][]connSample{}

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
		cs := connSample{
			ID:        c.ID,
			Host:      c.Metadata.Host,
			TotalDown: c.Download,
			DeltaDown: dDown,
			DownBps:   int64(float64(dDown) / dt),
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
			groupConnSamples[ch] = append(groupConnSamples[ch], cs)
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

		s.evaluateRule(ctx, now, dt, cfg, ocInfo, rule, sel, downBps, upBps, activeConns, groupConnSamples[rule.Group], connsSnap.Connections, testingNow)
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

// defaultVerifyNodeSpeed 对当前落地节点执行一次 1.5 秒、≤3MB 的轻量微探针，区分“节点自身带宽不足”与“对端网站限速”
func (s *Switcher) defaultVerifyNodeSpeed(ctx context.Context, cfg config.Config, leafNode string, minGuaranteedBps int64) (int64, error) {
	if strings.TrimSpace(leafNode) == "" {
		return 0, errors.New("缺少当前落地节点名")
	}
	defs, err := s.ocClient.LoadProxyDefs(cfg.OpenClash, []string{leafNode})
	if err != nil || len(defs) == 0 {
		return 0, fmt.Errorf("提取节点定义失败: %v", err)
	}
	s.mu.RLock()
	runDir := s.runDir
	s.mu.RUnlock()
	if runDir == "" {
		runDir = config.DefaultRunDir
	}

	sb, err := sandbox.Start(ctx, cfg.OpenClash.CorePath, runDir, defs, 1)
	if err != nil {
		return 0, err
	}
	defer sb.Close()

	bwSlot := sb.BandwidthSlot()
	if err := sb.SwitchSlot(ctx, bwSlot, leafNode); err != nil {
		return 0, err
	}

	tr := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
			return sandbox.DialSOCKS5(dctx, bwSlot.ProxyAddr, addr)
		},
		TLSHandshakeTimeout: 3 * time.Second,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
	}
	defer tr.CloseIdleConnections()

	dlCtx, dlCancel := context.WithTimeout(ctx, 2200*time.Millisecond)
	defer dlCancel()

	// 优先使用 3MB 轻量测速文件，极低流量完成带宽验真
	probeURL := "https://speed.cloudflare.com/__down?bytes=3145728"
	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, probeURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; XOS-Speedtest-Probe/1.0)")

	cli := &http.Client{Transport: tr}
	resp, err := cli.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	// 收到首字节后硬限 1.6 秒，并支持达标早停（>1.3x 流畅底线立即中止，进一步省流量）
	stopTimer := time.AfterFunc(1600*time.Millisecond, dlCancel)
	defer stopTimer.Stop()

	buf := make([]byte, 32*1024)
	start := time.Now()
	var total int64
	const maxBytes int64 = 3 * 1024 * 1024
	earlyPassBps := minGuaranteedBps * 13 / 10

	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			total += int64(n)
			elapsed := time.Since(start).Seconds()
			if total >= maxBytes {
				break
			}
			if elapsed >= 0.4 && earlyPassBps > 0 && int64(float64(total)/elapsed) >= earlyPassBps {
				break
			}
		}
		if rerr != nil {
			if rerr == io.EOF || dlCtx.Err() != nil {
				break
			}
			if total == 0 {
				return 0, rerr
			}
			break
		}
	}

	elapsed := time.Since(start).Seconds()
	if elapsed < 0.08 {
		elapsed = 0.08
	}
	return int64(float64(total) / elapsed), nil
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
	groupConns []connSample,
	conns []openclash.ConnectionEntry,
	testingNow bool,
) {
	mode := rule.Mode
	if mode == "" {
		mode = "load"
	}

	minGuarKBps := rule.StallMinGuaranteedKBps
	if minGuarKBps < 256 {
		minGuarKBps = 1536
	}
	minGuarBps := int64(minGuarKBps) * 1024
	stallHoldSec := rule.StallHoldSec
	if stallHoldSec < 6 {
		stallHoldSec = 16
	}
	delayRatioPct := rule.StallDelayRatioPct
	if delayRatioPct < 150 {
		delayRatioPct = 250
	}
	delayDeltaMs := rule.StallDelayDeltaMs
	if delayDeltaMs < 40 {
		delayDeltaMs = 100
	}

	var schedTarget, schedLabel string
	var schedIsPeak bool
	if mode == "schedule" || mode == "hybrid" {
		schedTarget, schedLabel, schedIsPeak = ResolveScheduledTarget(rule, now)
	}

	s.mu.Lock()
	rt, ok := s.runtimes[rule.ID]
	if !ok {
		rt = &ruleRuntime{
			stateLabel:   "观测中",
			trackedConns: map[string]*connStallTrack{},
		}
		s.runtimes[rule.ID] = rt
	}
	if rt.trackedConns == nil {
		rt.trackedConns = map[string]*connStallTrack{}
	}
	// 落地节点发生变化时，立即重置空载延迟基线与单流饥饿状态，避免旧节点基线污染新节点
	if sel.LeafNode != "" && rt.baselineLeaf != sel.LeafNode {
		rt.baselineLeaf = sel.LeafNode
		rt.baselineDelayMs = 0
		rt.baselineSamples = 0
		rt.lastBaselineAt = time.Time{}
		rt.trackedConns = map[string]*connStallTrack{}
		rt.stallStreakSec = 0
		rt.congStreak = 0
		rt.verifySuppressUntil = time.Time{}
		rt.lastVerifyNote = ""
		rt.lastVerifySpeedBps = 0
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

	// 1. 延迟探针调度：
	// - 开启按需抗卡顿：低载学习空载基线（每 120s 或首次立即学），带载期间每 10s 轻量探测抓队列膨胀
	// - 兼容传统带载拥堵与断流超时急救
	needProbe := false
	probeInterval := time.Duration(cfg.Switcher.ProbeIntervalS) * time.Second
	if probeInterval < 10*time.Second {
		probeInterval = 10 * time.Second
	}
	wantStallBase := mode != "schedule" && rule.TriggerOnStall && downBps < 150*1024 &&
		(rt.baselineDelayMs <= 0 || now.Sub(rt.lastBaselineAt) >= 120*time.Second)
	wantStallLoad := mode != "schedule" && rule.TriggerOnStall && downBps >= 150*1024
	wantLoadProbe := mode != "schedule" && rule.TriggerOnCongestion && downBps >= int64(rule.CongestionMinKBps)*1024

	if !testingNow && sel.LeafNode != "" {
		if wantStallLoad {
			effInterval := probeInterval
			if effInterval > 10*time.Second {
				effInterval = 10 * time.Second
			}
			if rt.lastProbeAt.IsZero() || now.Sub(rt.lastProbeAt) >= effInterval {
				needProbe = true
				rt.lastProbeAt = now
			}
		} else if wantStallBase {
			if rt.lastProbeAt.IsZero() || now.Sub(rt.lastProbeAt) >= 10*time.Second {
				needProbe = true
				rt.lastProbeAt = now
			}
		} else if rule.TriggerOnOutage || wantLoadProbe {
			if rt.lastProbeAt.IsZero() || now.Sub(rt.lastProbeAt) >= probeInterval {
				needProbe = true
				rt.lastProbeAt = now
			}
		}
	}
	probeFn := s.delayProbeFn
	verifyFn := s.verifySpeedFn
	s.mu.Unlock()

	if testingNow {
		s.mu.Lock()
		rt.stateLabel = "测速进行中（暂缓自动切流）"
		s.mu.Unlock()
		return
	}

	// 执行轻量延迟探针（不持锁）
	probed := false
	probedDelay := 0
	if needProbe && sel.LeafNode != "" && probeFn != nil {
		pCtx, pCancel := context.WithTimeout(context.Background(), time.Duration(cfg.Defaults.DelayTimeoutMs+1500)*time.Millisecond)
		d, err := probeFn(pCtx, ocInfo, sel.LeafNode, cfg.Defaults.DelayURL, cfg.Defaults.DelayTimeoutMs)
		pCancel()
		probed = true
		if err != nil || d <= 0 {
			probedDelay = -1
		} else {
			probedDelay = d
		}
	}

	s.mu.Lock()
	var stallBloatReason string
	if probed {
		rt.lastDelayMs = probedDelay
		// 空载/轻载时更新空载基线延迟（EMA 偏向下界过滤偶发尖刺）
		if probedDelay > 0 {
			if downBps < 150*1024 {
				if rt.baselineDelayMs <= 0 {
					rt.baselineDelayMs = float64(probedDelay)
				} else if float64(probedDelay) < rt.baselineDelayMs {
					rt.baselineDelayMs = rt.baselineDelayMs*0.6 + float64(probedDelay)*0.4
				} else {
					rt.baselineDelayMs = rt.baselineDelayMs*0.85 + float64(probedDelay)*0.15
				}
				rt.baselineSamples++
				rt.lastBaselineAt = now
			} else if rt.baselineDelayMs <= 0 {
				// 刚切入节点时直接处于拉流态，暂记首样本作为参考基线
				rt.baselineDelayMs = float64(probedDelay)
				rt.baselineSamples = 1
			}
		}

		isOutage := probedDelay <= 0 && (rule.TriggerOnOutage || (mode != "schedule" && rule.TriggerOnStall && downBps >= 80*1024))
		isLegacyCongested := mode != "schedule" && probedDelay > rule.CongestionDelayMs && rule.TriggerOnCongestion && downBps >= int64(rule.CongestionMinKBps)*1024

		// 信号一：相对空载基线延迟膨胀（Bufferbloat）检测
		// - 轻/中度膨胀（≥ 基线×ratio 且 +delta）：仅当当前整组速度 < 2x 流畅底线（防止满速狂飙误切！）
		// - 重度拥堵/假死（≥ 基线×4 且 +250ms，或绝对 ≥ 700ms）：直接判定严重拥堵
		isStallBloated := false
		if mode != "schedule" && rule.TriggerOnStall && probedDelay > 0 && downBps >= 150*1024 {
			base := rt.baselineDelayMs
			delta := probedDelay - int(base)
			mildBloat := base > 0 &&
				float64(probedDelay) >= base*float64(delayRatioPct)/100.0 &&
				delta >= delayDeltaMs &&
				downBps < minGuarBps*2
			severeBloat := (base > 0 && float64(probedDelay) >= base*4.0 && delta >= 250) || probedDelay >= 700
			if mildBloat || severeBloat {
				isStallBloated = true
				stallBloatReason = fmt.Sprintf("带载延迟膨胀（基线 %dms → 飙升至 %dms，当前下行 %s）", int(base), probedDelay, formatBps(downBps))
			}
		}

		if isOutage || isLegacyCongested || isStallBloated {
			rt.congStreak++
		} else {
			rt.congStreak = 0
		}
	}

	// 信号二：单连接持续饥饿低速追踪（区分“4K 正常脉冲缓冲” vs “硬限速/带宽不足持续转圈”）
	var stalledConnIDs []string
	var maxStarveSec float64
	var worstStallBps int64
	if mode != "schedule" && rule.TriggerOnStall {
		aliveIDs := make(map[string]bool, len(groupConns))
		for _, cs := range groupConns {
			aliveIDs[cs.ID] = true
		}
		for id := range rt.trackedConns {
			if !aliveIDs[id] {
				delete(rt.trackedConns, id)
			}
		}

		if downBps >= minGuarBps {
			// 整组速率已达到流畅底线，说明节点带宽完全够用，全部饥饿计数清零
			for _, tr := range rt.trackedConns {
				tr.starveSec = 0
				tr.windowBytes = 0
				tr.idleTicks = 0
			}
		} else {
			for _, cs := range groupConns {
				tr, exists := rt.trackedConns[cs.ID]
				if !exists {
					tr = &connStallTrack{host: cs.Host}
					rt.trackedConns[cs.ID] = tr
				}
				tr.lastDownBps = cs.DownBps
				if cs.DownBps >= minGuarBps {
					tr.starveSec = 0
					tr.windowBytes = 0
					tr.idleTicks = 0
				} else if cs.TotalDown >= 512*1024 && cs.DownBps >= 80*1024 {
					// 已累计 >=512KB 的流媒体/下载连接持续拉流，但速率始终低于流畅底线
					tr.starveSec += dt
					tr.windowBytes += cs.DeltaDown
					tr.idleTicks = 0
				} else if tr.starveSec > 0 && cs.DownBps > 0 && cs.DownBps < 80*1024 {
					// 饥饿途中偶发跌速挣扎（容忍 2 个 tick = 4s）
					tr.idleTicks++
					if tr.idleTicks <= 2 {
						tr.starveSec += dt
						tr.windowBytes += cs.DeltaDown
					} else {
						tr.starveSec = 0
						tr.windowBytes = 0
					}
				} else {
					// 0 流量或普通背景小连接：脉冲缓冲间隙会快速归零，杜绝流畅 4K 误触发
					tr.idleTicks++
					if tr.idleTicks >= 2 {
						tr.starveSec = 0
						tr.windowBytes = 0
					}
				}

				if tr.starveSec > maxStarveSec {
					maxStarveSec = tr.starveSec
				}
				if tr.starveSec >= float64(stallHoldSec) {
					stalledConnIDs = append(stalledConnIDs, cs.ID)
					avgBps := int64(float64(tr.windowBytes) / tr.starveSec)
					if worstStallBps == 0 || avgBps < worstStallBps {
						worstStallBps = avgBps
					}
				}
			}
		}
		rt.stallStreakSec = maxStarveSec
	} else {
		rt.stallStreakSec = 0
	}

	// 更新固定高流量（可选省流模式）与闲置连续计时器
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
	congTriggered := ((mode != "schedule" && (rule.TriggerOnCongestion || rule.TriggerOnStall)) || rule.TriggerOnOutage) && rt.congStreak >= congFailNeed
	forceBypassCooldown := probed && probedDelay <= 0 && (rule.TriggerOnOutage || rule.TriggerOnStall) && rt.congStreak >= congFailNeed

	// 预先判断当前是否真的存在可用的“升舱/换道”目标，避免无处可切时白跑微探针
	boostTarget := rule.BoostTarget
	if boostTarget == "" {
		boostTarget = rule.SimplePeakTarget
	}
	normalTarget := rule.NormalTarget
	if mode == "hybrid" && schedTarget != "" && !schedIsPeak {
		normalTarget = schedTarget
	}
	hasAlternativeOnStall := func() bool {
		if mode == "hybrid" && schedIsPeak {
			return (rule.FallbackTarget != "" && effectiveTarget != rule.FallbackTarget) || boostTarget == AutoTarget
		}
		if effectiveTarget == normalTarget {
			return boostTarget != "" && boostTarget != effectiveTarget
		}
		return (rule.FallbackTarget != "" && effectiveTarget != rule.FallbackTarget) || boostTarget == AutoTarget
	}()

	// 信号三：单流持续饥饿时触发 1 秒微探针验真（彻底区分“节点带宽不足” vs “对端网站限速”）
	needVerifyProbe := mode != "schedule" && rule.TriggerOnStall && len(stalledConnIDs) > 0 &&
		!inCooldown && hasAlternativeOnStall && now.After(rt.verifySuppressUntil)
	starveVerified := false
	var starveReason string

	if needVerifyProbe && !rule.StallVerifyProbe {
		starveVerified = true
		starveReason = fmt.Sprintf("带宽不足（持续拉流 %ds 仅 %s < 流畅底线 %s）", int(maxStarveSec), formatBps(worstStallBps), formatBps(minGuarBps))
	} else if needVerifyProbe && rule.StallVerifyProbe && verifyFn != nil {
		rt.stateLabel = "微探针验真中..."
		s.mu.Unlock()

		vCtx, vCancel := context.WithTimeout(context.Background(), 5*time.Second)
		measuredBps, vErr := verifyFn(vCtx, cfg, sel.LeafNode, minGuarBps)
		vCancel()

		s.mu.Lock()
		if vErr == nil && measuredBps >= minGuarBps {
			// 实证节点带宽充裕，是对端小网站限速 → 拒绝误切，并设 90 秒验真冷静期
			rt.lastVerifySpeedBps = measuredBps
			rt.lastVerifyNote = fmt.Sprintf("节点余量充足 (%s)，属对端限速，跳过误切", formatBps(measuredBps))
			rt.verifySuppressUntil = now.Add(90 * time.Second)
			rt.stallStreakSec = 0
			for _, tr := range rt.trackedConns {
				tr.starveSec = 0
				tr.windowBytes = 0
			}
		} else {
			// 实锤节点带宽不足（微探针也跑不到流畅底线，或连接超时）
			starveVerified = true
			rt.lastVerifySpeedBps = measuredBps
			if vErr != nil {
				rt.lastVerifyNote = "微探针超时/失败，确认节点卡顿"
				starveReason = fmt.Sprintf("带宽不足（持续拉流 %ds 仅 %s，微探针异常：%v）", int(maxStarveSec), formatBps(worstStallBps), vErr)
			} else {
				rt.lastVerifyNote = fmt.Sprintf("微探针实锤带宽不足 (%s < %s)", formatBps(measuredBps), formatBps(minGuarBps))
				starveReason = fmt.Sprintf("带宽不足（持续拉流 %ds 仅 %s，微探针实测 %s < 底线 %s）", int(maxStarveSec), formatBps(worstStallBps), formatBps(measuredBps), formatBps(minGuarBps))
			}
		}
	}

	needAntiStallSwitch := congTriggered || starveVerified
	antiStallDetail := func() string {
		if starveVerified && starveReason != "" {
			return starveReason
		}
		if stallBloatReason != "" {
			return fmt.Sprintf("%s（连续 %d 次）", stallBloatReason, rt.congStreak)
		}
		if rt.lastDelayMs <= 0 {
			return fmt.Sprintf("节点 %s 连续 %d 次延迟超时", sel.LeafNode, rt.congStreak)
		}
		return fmt.Sprintf("带载拥堵（下行 %s，延迟 %dms 连续 %d 次）", formatBps(downBps), rt.lastDelayMs, rt.congStreak)
	}

	var targetToSwitch, action, reason string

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
		// 时间 + 负载/抗卡顿双引擎：
		// - 高峰段按时间稳走高峰目标，但若高峰节点本身卡顿/带宽不足且配了兜底档或「自动选择」，同样自动换道
		// - 平时段优先按需抗卡顿（够用绝不切，不够用才切），闲置后平滑回切平时段目标
		slotChanged := rt.lastSlotKey != schedLabel || rt.lastScheduledTarget != schedTarget
		if slotChanged {
			rt.lastSlotKey = schedLabel
			rt.lastScheduledTarget = schedTarget
			if schedTarget != "" && effectiveTarget != schedTarget {
				busyDown := (rule.TriggerOnHighTraffic && downBps >= highThreshold) || (rule.TriggerOnStall && downBps >= minGuarBps)
				if !schedIsPeak && busyDown {
					// 保持当前高速节点，待后续闲置回切接管
				} else {
					targetToSwitch = schedTarget
					action = "schedule"
					reason = fmt.Sprintf("定时切换（%s）→ 基准目标", schedLabel)
				}
			}
		}
		if targetToSwitch == "" && (!inCooldown || forceBypassCooldown) {
			if schedIsPeak {
				if needAntiStallSwitch {
					if rule.FallbackTarget != "" && effectiveTarget != rule.FallbackTarget {
						targetToSwitch = rule.FallbackTarget
						action = "fallback"
						reason = "高峰时段" + antiStallDetail() + " → 切至兜底档"
					} else if boostTarget == AutoTarget {
						targetToSwitch = AutoTarget
						action = "boost"
						reason = "高峰时段" + antiStallDetail() + " → 自动换更优节点"
					}
				}
			} else {
				if effectiveTarget == normalTarget {
					if needAntiStallSwitch && boostTarget != "" && boostTarget != effectiveTarget {
						targetToSwitch = boostTarget
						action = "boost"
						reason = "平时段" + antiStallDetail() + " → 抗卡顿升舱"
					} else if rule.TriggerOnHighTraffic && rt.highStreakSec >= float64(rule.HighTrafficHoldSec) && boostTarget != "" && boostTarget != effectiveTarget {
						targetToSwitch = boostTarget
						action = "boost"
						reason = fmt.Sprintf("平时段持续高流量（下行 %s 持续 %d 秒）→ 临时升舱", formatBps(downBps), int(rt.highStreakSec))
					}
				} else {
					if needAntiStallSwitch {
						if rule.FallbackTarget != "" && effectiveTarget != rule.FallbackTarget {
							targetToSwitch = rule.FallbackTarget
							action = "fallback"
							reason = "高速档" + antiStallDetail() + " → 切至兜底档"
						} else if boostTarget == AutoTarget {
							targetToSwitch = AutoTarget
							action = "boost"
							reason = "高速档" + antiStallDetail() + " → 自动换更优节点"
						}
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
				} else if needAntiStallSwitch && rule.BoostTarget != "" && rule.BoostTarget != effectiveTarget {
					targetToSwitch = rule.BoostTarget
					action = "boost"
					reason = antiStallDetail() + " → 抗卡顿切换至高速档"
				} else if rule.TriggerOnHighTraffic && rt.highStreakSec >= float64(rule.HighTrafficHoldSec) && rule.BoostTarget != "" && rule.BoostTarget != effectiveTarget {
					targetToSwitch = rule.BoostTarget
					action = "boost"
					reason = fmt.Sprintf("下行持续 %s 达 %d 秒（阈值 %d KB/s）→ 自动升舱", formatBps(downBps), int(rt.highStreakSec), rule.HighTrafficKBps)
				}

			case rule.BoostTarget:
				if needAntiStallSwitch {
					if rule.FallbackTarget != "" && effectiveTarget != rule.FallbackTarget {
						targetToSwitch = rule.FallbackTarget
						action = "fallback"
						reason = "高速档" + antiStallDetail() + " → 切换至兜底档"
					} else if rule.BoostTarget == AutoTarget {
						targetToSwitch = AutoTarget
						action = "boost"
						reason = "高速档" + antiStallDetail() + " → 自动换更优节点"
					}
				} else if rule.AutoReturnEnable && !(rule.TriggerOnPeakHours && inPeak) &&
					rt.idleStreakSec >= float64(rule.ReturnIdleMin*60) &&
					rule.NormalTarget != "" && rule.NormalTarget != effectiveTarget {
					targetToSwitch = rule.NormalTarget
					action = "return"
					reason = fmt.Sprintf("低流量持续 %d 分钟（< %d KB/s）→ 平滑回切日常省流档", rule.ReturnIdleMin, rule.ReturnBelowKBps)
				}

			default:
				if needAntiStallSwitch {
					if rule.FallbackTarget != "" && effectiveTarget != rule.FallbackTarget {
						targetToSwitch = rule.FallbackTarget
						action = "fallback"
						reason = "当前节点" + antiStallDetail() + " → 切至兜底档"
					} else if rule.BoostTarget != "" && rule.BoostTarget != effectiveTarget {
						targetToSwitch = rule.BoostTarget
						action = "boost"
						reason = "当前节点" + antiStallDetail() + " → 抗卡顿切至高速档"
					}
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
		} else if rt.stallStreakSec > 0 && rule.TriggerOnStall && now.After(rt.verifySuppressUntil) {
			shown := int(rt.stallStreakSec)
			if shown > stallHoldSec {
				shown = stallHoldSec
			}
			rt.stateLabel = fmt.Sprintf("疑似带宽不足确认中 (%d/%ds)", shown, stallHoldSec)
		} else if rule.TriggerOnStall && now.Before(rt.verifySuppressUntil) {
			rt.stateLabel = "抗卡顿守护中（已验真非节点瓶颈）"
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
		} else if rule.TriggerOnStall {
			if mode == "hybrid" {
				rt.stateLabel = fmt.Sprintf("抗卡顿守护中（%s）", schedLabel)
			} else {
				rt.stateLabel = "抗卡顿守护中（当前够用）"
			}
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
		closedSet := map[string]bool{}
		// 优先：精准仅断开触发卡顿的拉流长连接，让 4K 播放器 1 秒无感续播新节点，不影响其他连接
		if (action == "boost" || action == "fallback") && rule.CloseStalledConnsOnBoost && len(stalledConnIDs) > 0 {
			for _, cid := range stalledConnIDs {
				if closedSet[cid] {
					continue
				}
				cCtx, cCancel := context.WithTimeout(context.Background(), 3*time.Second)
				if s.ocClient.CloseConnection(cCtx, ocInfo, cid) == nil {
					closedSet[cid] = true
					closedCount++
				}
				cCancel()
			}
		}
		if action == "boost" && rule.CloseHeavyConnsOnBoost {
			minBytes := int64(rule.HeavyConnMinMB) * 1024 * 1024
			for _, c := range conns {
				if closedSet[c.ID] || c.Download < minBytes {
					continue
				}
				for _, ch := range c.Chains {
					if ch == rule.Group {
						cCtx, cCancel := context.WithTimeout(context.Background(), 3*time.Second)
						if s.ocClient.CloseConnection(cCtx, ocInfo, c.ID) == nil {
							closedSet[c.ID] = true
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
	rt.stallStreakSec = 0
	rt.congStreak = 0
	rt.trackedConns = map[string]*connStallTrack{}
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
			st.BaselineDelayMs = int(rt.baselineDelayMs)
			st.HighTrafficStreakSec = int(rt.highStreakSec)
			st.StallStreakSec = int(rt.stallStreakSec)
			st.IdleStreakSec = int(rt.idleStreakSec)
			st.CongestionStreak = rt.congStreak
			st.LastVerifySpeedBps = rt.lastVerifySpeedBps
			st.LastVerifyNote = rt.lastVerifyNote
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
