package tester

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"

	"xos-speedtest/internal/config"
	"xos-speedtest/internal/openclash"
	"xos-speedtest/internal/sandbox"
)

type TestRequest struct {
	SourceMode       string   `json:"source_mode"` // "openclash" | "external"
	SampleMode       string   `json:"sample_mode"` // "all" | "per_region" | "per_provider"
	Group            string   `json:"group"`
	Provider         string   `json:"provider"`
	Keyword          string   `json:"keyword"`
	Nodes            []string `json:"nodes,omitempty"`
	ExternalRaw      string   `json:"external_raw,omitempty"` // 仅内存使用，绝不持久化
	ExcludeInfoNodes bool     `json:"exclude_info_nodes"`
	MaxNodes         int      `json:"max_nodes,omitempty"`
	BudgetBytes      int64    `json:"budget_bytes,omitempty"`

	// 精细分项开关
	EnableDelay     bool `json:"enable_delay"`
	SkipDeadNodes   bool `json:"skip_dead_nodes"`
	EnableSpeed     bool `json:"enable_speed"`
	EarlyStopEnable bool `json:"early_stop_enable"`
	EnableIP        bool `json:"enable_ip"`
	EnableOpenAI    bool `json:"enable_openai"`
	EnableGemini    bool `json:"enable_gemini"`
	EnableClaude    bool `json:"enable_claude"`
	EnableNetflix   bool `json:"enable_netflix"`
	EnableYouTube   bool `json:"enable_youtube"`

	// 单次可覆盖参数
	SpeedURL         string `json:"speed_url,omitempty"`
	SpeedDurationSec int    `json:"speed_duration_sec,omitempty"`
	SpeedMaxBytesMB  int    `json:"speed_max_bytes_mb,omitempty"`
	EarlyStopMinKBps int    `json:"early_stop_min_kbps,omitempty"`
	DelayTimeoutMs   int    `json:"delay_timeout_ms,omitempty"`

	// 内部元信息
	Trigger string `json:"trigger,omitempty"` // "manual" | "schedule_delay" | "schedule_bw" | "schedule_unlock" | "plan_slot" | "plan_delay"
	PlanID  string `json:"plan_id,omitempty"`
	Period  string `json:"period,omitempty"`  // "offpeak" | "day" | "peak"
}

type NodeResult struct {
	Name            string       `json:"name"`
	Type            string       `json:"type"`
	Provider        string       `json:"provider"`
	Region          string       `json:"region,omitempty"`
	SampleBucket    string       `json:"sample_bucket,omitempty"`
	Status          string       `json:"status"` // "pending" | "testing" | "done" | "skipped" | "error"
	DelayMs         int          `json:"delay_ms"`
	AvgSpeedBps     int64        `json:"avg_speed_bps"`
	PeakSpeedBps    int64        `json:"peak_speed_bps"`
	BytesDownloaded int64        `json:"bytes_downloaded"`
	EarlyStopped    bool         `json:"early_stopped,omitempty"`
	SpeedError      string       `json:"speed_error,omitempty"`
	IP              *IPInfo      `json:"ip,omitempty"`
	Unlock          UnlockResult `json:"unlock"`
	TestedAt        int64        `json:"tested_at"`
}

type RunSnapshot struct {
	RunID           string       `json:"run_id"`
	Trigger         string       `json:"trigger"`
	PlanID          string       `json:"plan_id,omitempty"`
	Period          string       `json:"period,omitempty"`
	SourceMode      string       `json:"source_mode"`
	SampleMode      string       `json:"sample_mode,omitempty"`
	CandidateNodes  int          `json:"candidate_nodes,omitempty"`
	Group           string       `json:"group,omitempty"`
	Provider        string       `json:"provider,omitempty"`
	Running         bool         `json:"running"`
	Stage           string       `json:"stage"` // "idle" | "preparing" | "delay" | "unlock" | "speed" | "done" | "stopped" | "error"
	StageText       string       `json:"stage_text"`
	StartedAt       int64        `json:"started_at"`
	FinishedAt      int64        `json:"finished_at"`
	TotalNodes      int          `json:"total_nodes"`
	AliveNodes      int          `json:"alive_nodes"`
	CompletedDelay  int          `json:"completed_delay"`
	CompletedUnlock int          `json:"completed_unlock"`
	CompletedSpeed  int          `json:"completed_speed"`
	CurrentNode     string       `json:"current_node,omitempty"`
	CurrentSpeedBps int64        `json:"current_speed_bps"`
	SpeedSamples    []int64      `json:"speed_samples,omitempty"`
	TotalBytes      int64        `json:"total_bytes"`
	Error           string       `json:"error,omitempty"`
	Options         RunOptions   `json:"options"`
	Results         []NodeResult `json:"results"`
}

type RunOptions struct {
	EnableDelay   bool `json:"enable_delay"`
	EnableSpeed   bool `json:"enable_speed"`
	EnableIP      bool `json:"enable_ip"`
	EnableOpenAI  bool `json:"enable_openai"`
	EnableGemini  bool `json:"enable_gemini"`
	EnableClaude  bool `json:"enable_claude"`
	EnableNetflix bool `json:"enable_netflix"`
	EnableYouTube bool `json:"enable_youtube"`
}

type OnCompleteFunc func(snap RunSnapshot)

type Runner struct {
	cfgMgr     *config.Manager
	ocClient   *openclash.Client
	runDir     string
	onComplete OnCompleteFunc

	mu       sync.RWMutex
	running  bool
	cancel   context.CancelFunc
	snapshot RunSnapshot
	nodeIdx  map[string]int
}

func NewRunner(cfgMgr *config.Manager, ocClient *openclash.Client, runDir string, onComplete OnCompleteFunc) *Runner {
	return &Runner{
		cfgMgr:     cfgMgr,
		ocClient:   ocClient,
		runDir:     runDir,
		onComplete: onComplete,
		snapshot: RunSnapshot{
			Stage:     "idle",
			StageText: "空闲",
			Results:   []NodeResult{},
		},
	}
}

func newRunID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

func (r *Runner) IsRunning() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.running
}

func (r *Runner) Snapshot() RunSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cp := r.snapshot
	cp.Results = make([]NodeResult, len(r.snapshot.Results))
	copy(cp.Results, r.snapshot.Results)
	cp.SpeedSamples = make([]int64, len(r.snapshot.SpeedSamples))
	copy(cp.SpeedSamples, r.snapshot.SpeedSamples)
	return cp
}

func (r *Runner) Stop() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.running || r.cancel == nil {
		return false
	}
	r.cancel()
	r.snapshot.StageText = "正在停止并清理沙箱..."
	return true
}

func (r *Runner) ClearIdle() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return false
	}
	r.nodeIdx = map[string]int{}
	r.snapshot = RunSnapshot{
		Stage:     "idle",
		StageText: "空闲",
		Results:   []NodeResult{},
	}
	return true
}

type preparedRun struct {
	cfg       config.Config
	nodes     []openclash.ProxyInfo
	proxyDefs []map[string]any
	ocRuntime *openclash.RuntimeInfo
}

func (r *Runner) prepareRun(ctx context.Context, cfg config.Config, req TestRequest) (*preparedRun, error) {
	var nodes []openclash.ProxyInfo
	var proxyDefs []map[string]any
	var ocRuntime *openclash.RuntimeInfo
	var err error

	if req.SourceMode == "external" {
		nodes, proxyDefs, err = r.ocClient.ParseExternalInput(ctx, cfg.OpenClash, req.ExternalRaw)
		if err != nil {
			return nil, err
		}
		if req.ExcludeInfoNodes {
			filtered := nodes[:0]
			for _, n := range nodes {
				if !n.IsInfoNode {
					filtered = append(filtered, n)
				}
			}
			nodes = filtered
		}
	} else {
		ocRuntime, err = r.ocClient.Discover(cfg.OpenClash)
		if err != nil || !ocRuntime.OpenClashRun {
			return nil, errors.New("未检测到运行中的 OpenClash 实例")
		}
		if len(req.Nodes) > 0 {
			ov, ovErr := r.ocClient.GetOverview(ctx, cfg.OpenClash)
			if ovErr != nil {
				return nil, ovErr
			}
			m := map[string]openclash.ProxyInfo{}
			for _, n := range ov.Nodes {
				m[n.Name] = n
			}
			for _, name := range req.Nodes {
				if pi, ok := m[name]; ok {
					nodes = append(nodes, pi)
				}
			}
		} else {
			nodes, err = r.ocClient.ResolveGroupNodes(ctx, cfg.OpenClash, req.Group, req.Provider, req.Keyword, req.ExcludeInfoNodes)
			if err != nil {
				return nil, err
			}
		}
	}

	if req.SampleMode == "all" && req.MaxNodes > 0 && len(nodes) > req.MaxNodes {
		nodes = nodes[:req.MaxNodes]
	}
	if len(nodes) == 0 {
		return nil, errors.New("当前筛选条件下没有可测试节点")
	}

	return &preparedRun{
		cfg:       cfg,
		nodes:     nodes,
		proxyDefs: proxyDefs,
		ocRuntime: ocRuntime,
	}, nil
}

func (r *Runner) Start(req TestRequest) (string, error) {
	if !req.EnableDelay && !req.EnableSpeed && !req.EnableIP &&
		!req.EnableOpenAI && !req.EnableGemini && !req.EnableClaude &&
		!req.EnableNetflix && !req.EnableYouTube {
		return "", errors.New("请至少开启一项检测内容")
	}

	if req.SourceMode == "" {
		req.SourceMode = "openclash"
	}
	req.SampleMode = config.NormalizeSampleMode(req.SampleMode, "all")
	if req.Trigger == "" {
		req.Trigger = "manual"
	}

	// 抢占运行锁后释放锁进行同步入参/节点解析校验，确保非法 YAML 或 0 节点立即同步返回 ok:false 且不留脏任务
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return "", errors.New("当前已有测速任务正在运行，请等待完成或先点击停止")
	}
	r.running = true
	r.mu.Unlock()

	cfg := r.cfgMgr.Get()
	prepCtx, prepCancel := context.WithTimeout(context.Background(), 12*time.Second)
	prep, err := r.prepareRun(prepCtx, cfg, req)
	prepCancel()
	if err != nil {
		r.mu.Lock()
		r.running = false
		r.mu.Unlock()
		return "", err
	}

	ctx, cancel := context.WithCancel(context.Background())
	runID := newRunID()
	r.mu.Lock()
	r.cancel = cancel
	r.nodeIdx = map[string]int{}
	r.snapshot = RunSnapshot{
		RunID:          runID,
		Trigger:        req.Trigger,
		PlanID:         req.PlanID,
		Period:         req.Period,
		SourceMode:     req.SourceMode,
		SampleMode:     req.SampleMode,
		CandidateNodes: len(prep.nodes),
		Group:          req.Group,
		Provider:       req.Provider,
		Running:        true,
		Stage:          "preparing",
		StageText:      fmt.Sprintf("已锁定 %d 个候选节点，正在准备测速...", len(prep.nodes)),
		StartedAt:      time.Now().Unix(),
		Options: RunOptions{
			EnableDelay:   req.EnableDelay,
			EnableSpeed:   req.EnableSpeed,
			EnableIP:      req.EnableIP,
			EnableOpenAI:  req.EnableOpenAI,
			EnableGemini:  req.EnableGemini,
			EnableClaude:  req.EnableClaude,
			EnableNetflix: req.EnableNetflix,
			EnableYouTube: req.EnableYouTube,
		},
		Results: []NodeResult{},
	}
	r.mu.Unlock()

	go r.execute(ctx, runID, req, prep)
	return runID, nil
}

func (r *Runner) needsSandbox(req TestRequest) bool {
	if req.SourceMode == "external" {
		return true
	}
	return req.EnableSpeed || req.EnableIP || req.EnableOpenAI || req.EnableGemini || req.EnableClaude || req.EnableNetflix || req.EnableYouTube
}

func (r *Runner) needsUnlockStage(req TestRequest) bool {
	return req.EnableIP || req.EnableOpenAI || req.EnableGemini || req.EnableClaude || req.EnableNetflix || req.EnableYouTube
}

func (r *Runner) execute(ctx context.Context, runID string, req TestRequest, prep *preparedRun) {
	var finalSnap RunSnapshot
	var sb *sandbox.Instance

	defer func() {
		if sb != nil {
			sb.Close()
		}
		r.mu.Lock()
		r.running = false
		r.cancel = nil
		r.snapshot.Running = false
		r.snapshot.CurrentNode = ""
		r.snapshot.CurrentSpeedBps = 0
		r.snapshot.FinishedAt = time.Now().Unix()
		if r.snapshot.Stage != "error" {
			if ctx.Err() != nil {
				r.snapshot.Stage = "stopped"
				r.snapshot.StageText = "已手动停止"
			} else {
				r.snapshot.Stage = "done"
				r.snapshot.StageText = "测速完成"
			}
		}
		finalSnap = r.snapshot
		finalSnap.Results = append([]NodeResult(nil), r.snapshot.Results...)
		r.mu.Unlock()

		if r.onComplete != nil && len(finalSnap.Results) > 0 {
			r.onComplete(finalSnap)
		}
	}()

	cfg := prep.cfg
	def := cfg.Defaults
	if req.SpeedURL == "" {
		req.SpeedURL = def.SpeedURL
	}
	if req.SpeedDurationSec <= 0 {
		req.SpeedDurationSec = def.SpeedDurationSec
	}
	if req.SpeedMaxBytesMB <= 0 {
		req.SpeedMaxBytesMB = def.SpeedMaxBytesMB
	}
	if req.EarlyStopMinKBps <= 0 {
		req.EarlyStopMinKBps = def.EarlyStopMinKBps
	}
	if req.DelayTimeoutMs <= 0 {
		req.DelayTimeoutMs = def.DelayTimeoutMs
	}

	nodes := prep.nodes
	proxyDefs := prep.proxyDefs
	ocRuntime := prep.ocRuntime
	var err error

	// 若为外部订阅，必须先启动沙箱（因主 OpenClash 中不存在这些节点）
	if req.SourceMode == "external" {
		r.setStage("preparing", fmt.Sprintf("正在启动零干扰沙箱内核（共 %d 个外部节点）...", len(nodes)))
		slots := def.UnlockConcurrency
		if !r.needsUnlockStage(req) {
			slots = 1
		}
		sb, err = sandbox.Start(ctx, cfg.OpenClash.CorePath, r.runDir, proxyDefs, slots)
		if err != nil {
			r.fail(err.Error())
			return
		}
	}

	// 2. 根据抽样模式分流：
	//   - per_region / per_provider：按桶并发、桶内从第 1 个顺延探活，抽到 1 个可用节点即止（大幅提速省流量）
	//   - all：保留全部候选节点并按开关测真延迟
	sampledDelayDone := false
	if req.SampleMode == "per_region" || req.SampleMode == "per_provider" {
		nodes, sampledDelayDone = r.selectSampledNodes(ctx, nodes, req, ocRuntime, sb, def.DelayURL, def.DelayConcurrency)
		if ctx.Err() != nil || len(nodes) == 0 {
			return
		}
		if req.MaxNodes > 0 && len(nodes) > req.MaxNodes {
			// 截断前优先保留存活节点（维持原相对顺序），避免排在前面的超时桶占满名额
			r.mu.Lock()
			type paired struct {
				node openclash.ProxyInfo
				res  NodeResult
			}
			pairs := make([]paired, 0, len(nodes))
			for _, n := range nodes {
				if idx, ok := r.nodeIdx[n.Name]; ok && idx < len(r.snapshot.Results) {
					pairs = append(pairs, paired{node: n, res: r.snapshot.Results[idx]})
				}
			}
			sort.SliceStable(pairs, func(i, j int) bool {
				iAlive := pairs[i].res.DelayMs > 0
				jAlive := pairs[j].res.DelayMs > 0
				return iAlive && !jAlive
			})
			if len(pairs) > req.MaxNodes {
				pairs = pairs[:req.MaxNodes]
			}
			nodes = make([]openclash.ProxyInfo, len(pairs))
			newResults := make([]NodeResult, len(pairs))
			r.nodeIdx = map[string]int{}
			alive := 0
			for i, p := range pairs {
				nodes[i] = p.node
				newResults[i] = p.res
				r.nodeIdx[p.res.Name] = i
				if p.res.DelayMs > 0 {
					alive++
				}
			}
			r.snapshot.Results = newResults
			r.snapshot.TotalNodes = len(newResults)
			r.snapshot.AliveNodes = alive
			r.mu.Unlock()
		}
	} else {
		// 全量模式：初始化结果表
		r.mu.Lock()
		r.snapshot.TotalNodes = len(nodes)
		r.snapshot.Results = make([]NodeResult, len(nodes))
		for i, n := range nodes {
			r.nodeIdx[n.Name] = i
			r.snapshot.Results[i] = NodeResult{
				Name:     n.Name,
				Type:     n.Type,
				Provider: n.Provider,
				Region:   n.Region,
				Status:   "pending",
			}
		}
		r.mu.Unlock()

		if req.EnableDelay {
			r.setStage("delay", fmt.Sprintf("正在并发测真延迟（0/%d）...", len(nodes)))
			r.runDelayStage(ctx, nodes, req, ocRuntime, sb, def.DelayURL, def.DelayConcurrency)
			if ctx.Err() != nil {
				return
			}
		}
	}

	// 计算进入后续阶段的节点
	activeNodes := make([]openclash.ProxyInfo, 0, len(nodes))
	r.mu.RLock()
	for _, n := range nodes {
		idx, ok := r.nodeIdx[n.Name]
		if !ok {
			continue
		}
		res := r.snapshot.Results[idx]
		if (req.EnableDelay || sampledDelayDone) && req.SkipDeadNodes && res.DelayMs <= 0 {
			continue
		}
		activeNodes = append(activeNodes, n)
	}
	r.mu.RUnlock()

	if len(activeNodes) == 0 {
		return
	}

	// 若为 OpenClash 模式且需要解锁或下载测速，此时只为存活代表节点启动轻量沙箱（启动更快、内存更小）
	if req.SourceMode != "external" && r.needsSandbox(req) && sb == nil {
		r.setStage("preparing", fmt.Sprintf("正在为 %d 个目标节点启动零干扰沙箱内核...", len(activeNodes)))
		names := make([]string, len(activeNodes))
		for i, n := range activeNodes {
			names[i] = n.Name
		}
		proxyDefs, err = r.ocClient.LoadProxyDefs(cfg.OpenClash, names)
		if err != nil {
			r.fail("提取 OpenClash 节点定义失败: " + err.Error())
			return
		}
		slots := def.UnlockConcurrency
		if !r.needsUnlockStage(req) {
			slots = 1
		}
		sb, err = sandbox.Start(ctx, cfg.OpenClash.CorePath, r.runDir, proxyDefs, slots)
		if err != nil {
			r.fail(err.Error())
			return
		}
	}

	// 3. Stage 2: 落地 IP 与 AI/流媒体解锁探测（多槽并发）
	if r.needsUnlockStage(req) {
		r.setStage("unlock", fmt.Sprintf("正在并发探测落地 IP 与解锁（0/%d）...", len(activeNodes)))
		r.runUnlockStage(ctx, activeNodes, req, sb, time.Duration(def.UnlockTimeoutSec)*time.Second)
		if ctx.Err() != nil {
			return
		}
	}

	// 4. Stage 3: 真实下载速度测试（严格单线程串行）
	if req.EnableSpeed {
		r.setStage("speed", fmt.Sprintf("正在串行测试真实下载带宽（0/%d）...", len(activeNodes)))
		r.runSpeedStage(ctx, activeNodes, req, sb, def)
	}
}

func (r *Runner) fail(msg string) {
	r.mu.Lock()
	r.snapshot.Stage = "error"
	r.snapshot.StageText = msg
	r.snapshot.Error = msg
	r.mu.Unlock()
}

func (r *Runner) setStage(stage, text string) {
	r.mu.Lock()
	r.snapshot.Stage = stage
	r.snapshot.StageText = text
	r.mu.Unlock()
}

type sampleBucket struct {
	key   string
	nodes []openclash.ProxyInfo
}

// selectSampledNodes 跨桶并发、桶内严格从第 1 个节点顺序探活，命中第一个可用节点立刻停止探测该桶剩余节点
func (r *Runner) selectSampledNodes(
	ctx context.Context,
	nodes []openclash.ProxyInfo,
	req TestRequest,
	ocRuntime *openclash.RuntimeInfo,
	sb *sandbox.Instance,
	delayURL string,
	conc int,
) ([]openclash.ProxyInfo, bool) {
	bucketMap := map[string]*sampleBucket{}
	var buckets []*sampleBucket

	for _, n := range nodes {
		prov := n.Provider
		if prov == "" {
			prov = config.ExtractProvider(n.Name)
		}
		reg := n.Region
		if reg == "" {
			reg = config.ExtractRegion(n.Name)
		}
		n.Provider = prov
		n.Region = reg

		key := prov
		if req.SampleMode == "per_region" {
			key = prov + " · " + reg
		}
		b, exists := bucketMap[key]
		if !exists {
			b = &sampleBucket{key: key}
			bucketMap[key] = b
			buckets = append(buckets, b)
		}
		b.nodes = append(b.nodes, n)
	}

	modeLabel := "每服务商抽 1 个可用节点"
	if req.SampleMode == "per_region" {
		modeLabel = "每地区抽 1 个可用节点"
	}

	// 预先为每个桶占位初始化结果列表，便于实时展示进度
	r.mu.Lock()
	r.snapshot.TotalNodes = len(buckets)
	r.snapshot.Stage = "delay"
	r.snapshot.StageText = fmt.Sprintf("正在抽样探活（%s，0/%d 组）...", modeLabel, len(buckets))
	r.snapshot.Results = make([]NodeResult, len(buckets))
	for i, b := range buckets {
		first := b.nodes[0]
		r.snapshot.Results[i] = NodeResult{
			Name:         first.Name,
			Type:         first.Type,
			Provider:     first.Provider,
			Region:       first.Region,
			SampleBucket: b.key,
			Status:       "testing",
		}
	}
	r.mu.Unlock()

	// 跨桶并发上限限制为 4（每桶内 6 并发 = 最高 24 并发），保护主 OpenClash CPU 与连接表
	bucketConc := conc / 4
	if bucketConc < 2 {
		bucketConc = 2
	}
	if bucketConc > 4 {
		bucketConc = 4
	}
	sem := make(chan struct{}, bucketConc)
	picked := make([]openclash.ProxyInfo, len(buckets))
	var wg sync.WaitGroup

	const batchSize = 6
	for idx, b := range buckets {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, bucket *sampleBucket) {
			defer wg.Done()
			defer func() { <-sem }()

			chosen := bucket.nodes[0]
			chosenDelay := -1
			hitIndex := 0

			// 桶内按 batchSize 小批次并发探活：保持严格从第 1 个起按顺序优先选中最靠前的可用节点，
			// 同时在整桶大面积超时时将耗时压缩 6 倍以上。
			for start := 0; start < len(bucket.nodes); start += batchSize {
				if ctx.Err() != nil {
					break
				}
				end := start + batchSize
				if end > len(bucket.nodes) {
					end = len(bucket.nodes)
				}
				slice := bucket.nodes[start:end]
				delays := make([]int, len(slice))
				var bwg sync.WaitGroup
				for j, cand := range slice {
					bwg.Add(1)
					go func(pos int, node openclash.ProxyInfo) {
						defer bwg.Done()
						var delay int
						var err error
						if req.SourceMode == "external" && sb != nil {
							delay, err = sb.TestDelay(ctx, node.Name, delayURL, req.DelayTimeoutMs)
						} else if ocRuntime != nil {
							delay, err = r.ocClient.TestDelay(ctx, ocRuntime, node.Name, delayURL, req.DelayTimeoutMs)
						}
						if err == nil && delay > 0 {
							delays[pos] = delay
						}
					}(j, cand)
				}
				bwg.Wait()

				found := false
				for j, d := range delays {
					if d > 0 {
						chosen = slice[j]
						chosenDelay = d
						hitIndex = start + j + 1
						found = true
						break
					}
				}
				if found {
					break
				}
			}

			picked[i] = chosen
			r.mu.Lock()
			res := NodeResult{
				Name:         chosen.Name,
				Type:         chosen.Type,
				Provider:     chosen.Provider,
				Region:       chosen.Region,
				SampleBucket: fmt.Sprintf("%s（第%d/%d个命中）", bucket.key, hitIndex, len(bucket.nodes)),
				DelayMs:      chosenDelay,
				TestedAt:     time.Now().Unix(),
			}
			if chosenDelay > 0 {
				r.snapshot.AliveNodes++
				if !req.EnableSpeed && !r.needsUnlockStage(req) {
					res.Status = "done"
				} else {
					res.Status = "pending"
				}
			} else {
				res.SampleBucket = fmt.Sprintf("%s（共%d个均超时）", bucket.key, len(bucket.nodes))
				if !req.EnableSpeed && !r.needsUnlockStage(req) {
					res.Status = "error"
				} else {
					res.Status = "skipped"
				}
			}
			r.snapshot.Results[i] = res
			r.nodeIdx[chosen.Name] = i
			r.snapshot.CompletedDelay++
			r.snapshot.StageText = fmt.Sprintf("正在抽样探活（%s，%d/%d 组，命中 %d）", modeLabel, r.snapshot.CompletedDelay, len(buckets), r.snapshot.AliveNodes)
			r.mu.Unlock()
		}(idx, b)
	}
	wg.Wait()

	// 过滤掉未初始化的空项（如中途手动停止）
	out := make([]openclash.ProxyInfo, 0, len(picked))
	for _, n := range picked {
		if n.Name != "" {
			out = append(out, n)
		}
	}
	return out, true
}

func (r *Runner) runDelayStage(ctx context.Context, nodes []openclash.ProxyInfo, req TestRequest, ocRuntime *openclash.RuntimeInfo, sb *sandbox.Instance, delayURL string, conc int) {
	// 跨桶并发上限限制为 4（每桶内 6 并发 = 最高 24 并发），保护主 OpenClash CPU 与连接表
	bucketConc := conc / 4
	if bucketConc < 2 {
		bucketConc = 2
	}
	if bucketConc > 4 {
		bucketConc = 4
	}
	sem := make(chan struct{}, bucketConc)
	var wg sync.WaitGroup

	for _, n := range nodes {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(node openclash.ProxyInfo) {
			defer wg.Done()
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}

			var delay int
			var err error
			if req.SourceMode == "external" && sb != nil {
				delay, err = sb.TestDelay(ctx, node.Name, delayURL, req.DelayTimeoutMs)
			} else if ocRuntime != nil {
				delay, err = r.ocClient.TestDelay(ctx, ocRuntime, node.Name, delayURL, req.DelayTimeoutMs)
			}

			r.mu.Lock()
			idx, ok := r.nodeIdx[node.Name]
			if !ok {
				r.mu.Unlock()
				return
			}
			if err != nil || delay <= 0 {
				r.snapshot.Results[idx].DelayMs = -1
				if !req.EnableSpeed && !r.needsUnlockStage(req) {
					r.snapshot.Results[idx].Status = "error"
				} else if req.SkipDeadNodes {
					r.snapshot.Results[idx].Status = "skipped"
				}
			} else {
				r.snapshot.Results[idx].DelayMs = delay
				r.snapshot.AliveNodes++
				if !req.EnableSpeed && !r.needsUnlockStage(req) {
					r.snapshot.Results[idx].Status = "done"
				}
			}
			r.snapshot.Results[idx].TestedAt = time.Now().Unix()
			r.snapshot.CompletedDelay++
			r.snapshot.StageText = fmt.Sprintf("正在并发测真延迟（%d/%d，可用 %d）", r.snapshot.CompletedDelay, r.snapshot.TotalNodes, r.snapshot.AliveNodes)
			r.mu.Unlock()
		}(n)
	}
	wg.Wait()
}

func (r *Runner) runUnlockStage(ctx context.Context, nodes []openclash.ProxyInfo, req TestRequest, sb *sandbox.Instance, timeout time.Duration) {
	slots := sb.ProbeSlots()
	jobs := make(chan openclash.ProxyInfo, len(nodes))
	for _, n := range nodes {
		jobs <- n
	}
	close(jobs)

	var wg sync.WaitGroup
	for _, slot := range slots {
		wg.Add(1)
		go func(sl *sandbox.Slot) {
			defer wg.Done()
			for node := range jobs {
				if ctx.Err() != nil {
					return
				}
				r.mu.Lock()
				idx, ok := r.nodeIdx[node.Name]
				if !ok {
					r.mu.Unlock()
					continue
				}
				r.snapshot.Results[idx].Status = "testing"
				r.mu.Unlock()

				if err := sb.SwitchSlot(ctx, sl, node.Name); err != nil {
					r.mu.Lock()
					r.snapshot.CompletedUnlock++
					r.mu.Unlock()
					continue
				}

				var ipInfo *IPInfo
				var unlock UnlockResult
				var pwg sync.WaitGroup

				if req.EnableIP {
					pwg.Add(1)
					go func() {
						defer pwg.Done()
						ipInfo = ProbeIPInfo(ctx, sl.ProxyAddr, timeout)
					}()
				}
				if req.EnableOpenAI {
					pwg.Add(1)
					go func() {
						defer pwg.Done()
						unlock.OpenAI = ProbeOpenAI(ctx, sl.ProxyAddr, timeout)
					}()
				}
				if req.EnableGemini {
					pwg.Add(1)
					go func() {
						defer pwg.Done()
						unlock.Gemini = ProbeGemini(ctx, sl.ProxyAddr, timeout)
					}()
				}
				if req.EnableClaude {
					pwg.Add(1)
					go func() {
						defer pwg.Done()
						unlock.Claude = ProbeClaude(ctx, sl.ProxyAddr, timeout)
					}()
				}
				if req.EnableNetflix {
					pwg.Add(1)
					go func() {
						defer pwg.Done()
						unlock.Netflix = ProbeNetflix(ctx, sl.ProxyAddr, timeout)
					}()
				}
				if req.EnableYouTube {
					pwg.Add(1)
					go func() {
						defer pwg.Done()
						unlock.YouTube = ProbeYouTube(ctx, sl.ProxyAddr, timeout)
					}()
				}
				pwg.Wait()

				r.mu.Lock()
				r.snapshot.Results[idx].IP = ipInfo
				r.snapshot.Results[idx].Unlock = unlock
				r.snapshot.Results[idx].TestedAt = time.Now().Unix()
				if !req.EnableSpeed {
					r.snapshot.Results[idx].Status = "done"
				}
				r.snapshot.CompletedUnlock++
				r.snapshot.StageText = fmt.Sprintf("正在探测落地 IP 与解锁（%d/%d）", r.snapshot.CompletedUnlock, len(nodes))
				r.mu.Unlock()
			}
		}(slot)
	}
	wg.Wait()
}

func (r *Runner) runSpeedStage(ctx context.Context, nodes []openclash.ProxyInfo, req TestRequest, sb *sandbox.Instance, def config.TestDefaults) {
	bwSlot := sb.BandwidthSlot()
	maxBytes := int64(req.SpeedMaxBytesMB) * 1024 * 1024
	duration := time.Duration(req.SpeedDurationSec) * time.Second
	warmup := time.Duration(def.SpeedWarmupMs) * time.Millisecond
	earlyAfter := time.Duration(def.EarlyStopAfterMs) * time.Millisecond
	earlyMinBps := int64(req.EarlyStopMinKBps) * 1024

	for i, node := range nodes {
		if ctx.Err() != nil {
			return
		}
		if req.BudgetBytes > 0 {
			r.mu.RLock()
			used := r.snapshot.TotalBytes
			r.mu.RUnlock()
			if used >= req.BudgetBytes {
				r.setStage("speed", "已达到本轮流量预算上限，提前结束带宽测速")
				return
			}
		}

		r.mu.Lock()
		idx, ok := r.nodeIdx[node.Name]
		if !ok {
			r.mu.Unlock()
			continue
		}
		r.snapshot.Results[idx].Status = "testing"
		r.snapshot.CurrentNode = node.Name
		r.snapshot.CurrentSpeedBps = 0
		r.snapshot.SpeedSamples = nil
		r.snapshot.StageText = fmt.Sprintf("串行下载测速（%d/%d）：%s", i+1, len(nodes), node.Name)
		r.mu.Unlock()

		if err := sb.SwitchSlot(ctx, bwSlot, node.Name); err != nil {
			r.mu.Lock()
			r.snapshot.Results[idx].Status = "error"
			r.snapshot.Results[idx].SpeedError = err.Error()
			r.snapshot.CompletedSpeed++
			r.mu.Unlock()
			continue
		}

		res := r.measureNodeDownload(ctx, bwSlot.ProxyAddr, req.SpeedURL, duration, warmup, maxBytes, req.EarlyStopEnable, earlyAfter, earlyMinBps)

		r.mu.Lock()
		r.snapshot.Results[idx].AvgSpeedBps = res.avgBps
		r.snapshot.Results[idx].PeakSpeedBps = res.peakBps
		r.snapshot.Results[idx].BytesDownloaded = res.totalBytes
		r.snapshot.Results[idx].EarlyStopped = res.earlyStopped
		r.snapshot.Results[idx].SpeedError = res.errMsg
		r.snapshot.Results[idx].TestedAt = time.Now().Unix()
		if res.errMsg != "" && res.totalBytes == 0 {
			r.snapshot.Results[idx].Status = "error"
		} else {
			r.snapshot.Results[idx].Status = "done"
		}
		r.snapshot.TotalBytes += res.totalBytes
		r.snapshot.CompletedSpeed++
		r.mu.Unlock()
	}
}

type downloadMetrics struct {
	avgBps       int64
	peakBps      int64
	totalBytes   int64
	earlyStopped bool
	errMsg       string
}

func (r *Runner) measureNodeDownload(
	parentCtx context.Context,
	proxyAddr, speedURL string,
	duration, warmup time.Duration,
	maxBytes int64,
	earlyStop bool,
	earlyAfter time.Duration,
	earlyMinBps int64,
) downloadMetrics {
	// 留出 4 秒给连接握手，实际下载限时从收到首字节后计算
	reqCtx, cancel := context.WithTimeout(parentCtx, duration+8*time.Second)
	defer cancel()

	cli := newSOCKS5Client(proxyAddr, 0, true)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, speedURL, nil)
	if err != nil {
		return downloadMetrics{errMsg: err.Error()}
	}
	req.Header.Set("User-Agent", browserUA)

	resp, err := cli.Do(req)
	if err != nil {
		if parentCtx.Err() != nil {
			return downloadMetrics{errMsg: "已停止"}
		}
		return downloadMetrics{errMsg: "连接超时或中断"}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return downloadMetrics{errMsg: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}

	// 从收到响应头开始精准计时，即使远端节点卡死不发字节也能准时中止，绝不僵尸阻塞
	hardStopTimer := time.AfterFunc(duration+1200*time.Millisecond, cancel)
	defer hardStopTimer.Stop()

	buf := make([]byte, 32*1024)
	start := time.Now()
	lastTick := start
	var totalBytes int64
	var tickBytes int64
	var warmupBytes int64
	var warmupSet bool
	var warmupTime time.Time
	var peakBps int64
	var earlyStopped bool

	for {
		n, readErr := resp.Body.Read(buf)
		now := time.Now()
		elapsed := now.Sub(start)

		if n > 0 {
			totalBytes += int64(n)
			tickBytes += int64(n)

			if !warmupSet && elapsed >= warmup {
				warmupSet = true
				warmupBytes = totalBytes
				warmupTime = now
			}

			if now.Sub(lastTick) >= 250*time.Millisecond {
				dt := now.Sub(lastTick).Seconds()
				instBps := int64(float64(tickBytes) / dt)
				if instBps > peakBps {
					peakBps = instBps
				}
				r.mu.Lock()
				r.snapshot.CurrentSpeedBps = instBps
				r.snapshot.SpeedSamples = append(r.snapshot.SpeedSamples, instBps)
				if len(r.snapshot.SpeedSamples) > 28 {
					r.snapshot.SpeedSamples = r.snapshot.SpeedSamples[len(r.snapshot.SpeedSamples)-28:]
				}
				r.mu.Unlock()
				lastTick = now
				tickBytes = 0
			}
		}

		if earlyStop && elapsed >= earlyAfter {
			curAvg := int64(float64(totalBytes) / elapsed.Seconds())
			if curAvg < earlyMinBps {
				earlyStopped = true
				cancel()
				break
			}
		}

		if elapsed >= duration || totalBytes >= maxBytes {
			cancel()
			break
		}

		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			if totalBytes == 0 {
				return downloadMetrics{errMsg: "下载中断"}
			}
			break
		}
	}

	end := time.Now()
	var avgBps int64
	if warmupSet && end.Sub(warmupTime) > 300*time.Millisecond && totalBytes > warmupBytes {
		avgBps = int64(float64(totalBytes-warmupBytes) / end.Sub(warmupTime).Seconds())
	} else if sec := end.Sub(start).Seconds(); sec > 0.05 {
		avgBps = int64(float64(totalBytes) / sec)
	}
	if avgBps > peakBps {
		peakBps = avgBps
	}
	return downloadMetrics{
		avgBps:       avgBps,
		peakBps:      peakBps,
		totalBytes:   totalBytes,
		earlyStopped: earlyStopped,
	}
}
