package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	DefaultDataDir = "/etc/xos-speedtest"
	DefaultRunDir  = "/tmp/xos-speedtest"
	DefaultSock    = "/var/run/xos-speedtest.sock"
)

type SpeedSource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

type TestDefaults struct {
	SampleMode        string        `json:"sample_mode"` // "all" | "per_region" | "per_provider"
	DelayURL          string        `json:"delay_url"`
	DelayTimeoutMs    int           `json:"delay_timeout_ms"`
	DelayConcurrency  int           `json:"delay_concurrency"`
	SpeedURL          string        `json:"speed_url"`
	SpeedSources      []SpeedSource `json:"speed_sources"`
	SpeedDurationSec  int           `json:"speed_duration_sec"`
	SpeedWarmupMs     int           `json:"speed_warmup_ms"`
	SpeedMaxBytesMB   int           `json:"speed_max_bytes_mb"`
	EarlyStopEnable   bool          `json:"early_stop_enable"`
	EarlyStopAfterMs  int           `json:"early_stop_after_ms"`
	EarlyStopMinKBps  int           `json:"early_stop_min_kbps"`
	UnlockConcurrency int           `json:"unlock_concurrency"`
	UnlockTimeoutSec  int           `json:"unlock_timeout_sec"`
	SkipDeadNodes     bool          `json:"skip_dead_nodes"`
	OffPeakStartHour  int           `json:"offpeak_start_hour"`
	OffPeakEndHour    int           `json:"offpeak_end_hour"`
	DayStartHour      int           `json:"day_start_hour"`
	DayEndHour        int           `json:"day_end_hour"`
	PeakStartHour     int           `json:"peak_start_hour"`
	PeakEndHour       int           `json:"peak_end_hour"`
	RetentionDays     int           `json:"retention_days"`
}

type DelaySchedule struct {
	Enabled     bool   `json:"enabled"`
	IntervalMin int    `json:"interval_min"`
	Group       string `json:"group"`
	Provider    string `json:"provider"`
	SampleMode  string `json:"sample_mode"`
}

type BandwidthSchedule struct {
	Enabled          bool     `json:"enabled"`
	Times            []string `json:"times"`
	Group            string   `json:"group"`
	Provider         string   `json:"provider"`
	SampleMode       string   `json:"sample_mode"`
	MaxNodes         int      `json:"max_nodes"`
	SpeedDurationSec int      `json:"speed_duration_sec"`
	SpeedMaxBytesMB  int      `json:"speed_max_bytes_mb"`
	DailyBudgetMB    int      `json:"daily_budget_mb"`
}

type UnlockSchedule struct {
	Enabled    bool     `json:"enabled"`
	Times      []string `json:"times"`
	Group      string   `json:"group"`
	Provider   string   `json:"provider"`
	SampleMode string   `json:"sample_mode"`
	CheckIP    bool     `json:"check_ip"`
	OpenAI     bool     `json:"openai"`
	Gemini     bool     `json:"gemini"`
	Claude     bool     `json:"claude"`
	Netflix    bool     `json:"netflix"`
	YouTube    bool     `json:"youtube"`
}

type Schedules struct {
	Delay     DelaySchedule     `json:"delay"`
	Bandwidth BandwidthSchedule `json:"bandwidth"`
	Unlock    UnlockSchedule    `json:"unlock"`
}

type OpenClashSettings struct {
	CorePath   string `json:"core_path"`
	ConfigPath string `json:"config_path"`
}

type TimeSlotRule struct {
	Label  string `json:"label"`
	Start  string `json:"start"`  // "HH:MM"
	End    string `json:"end"`    // "HH:MM" (支持 "24:00" 及跨午夜如 "20:00"~"01:00")
	Target string `json:"target"` // 目标策略组内可选项
}

type SwitchRule struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Enabled        bool   `json:"enabled"`
	Mode           string `json:"mode"` // "load" (按负载) | "schedule" (纯按时间) | "hybrid" (时间+负载混合)
	Group          string `json:"group"`
	NormalTarget   string `json:"normal_target"`
	BoostTarget    string `json:"boost_target"`
	FallbackTarget string `json:"fallback_target,omitempty"`

	// 按时间切换配置（支持简单自定义：高峰段+平时段，或详细自定义：多时段自由编排）
	ScheduleMode      string         `json:"schedule_mode"`       // "simple" | "detailed"
	SimplePeakStart   string         `json:"simple_peak_start"`   // 默认 "18:00"
	SimplePeakEnd     string         `json:"simple_peak_end"`     // 默认 "24:00"
	SimplePeakTarget  string         `json:"simple_peak_target"`  // 高峰段目标（为空则默认复用 BoostTarget）
	SimpleOffTarget   string         `json:"simple_off_target"`   // 平时段目标（为空则默认复用 NormalTarget）
	DetailedSlots     []TimeSlotRule `json:"detailed_slots,omitempty"`
	DetailedDefault   string         `json:"detailed_default,omitempty"`

	// 按负载与按需抗卡顿切换配置
	TriggerOnStall           bool `json:"trigger_on_stall"`             // 按需抗卡顿（够用绝不切，带宽不足/排队卡顿才切）
	StallMinGuaranteedKBps   int  `json:"stall_min_guaranteed_kbps"`    // 最低流畅保障速率，默认 1536 KB/s (1.5 MB/s)
	StallHoldSec             int  `json:"stall_hold_sec"`               // 持续饥饿低速确认秒数，默认 16s
	StallDelayRatioPct       int  `json:"stall_delay_ratio_pct"`        // 带载延迟相对空载基线膨胀阈值(%)，默认 250 (2.5x)
	StallDelayDeltaMs        int  `json:"stall_delay_delta_ms"`         // 带载延迟相对空载基线最小增量(ms)，默认 100
	StallVerifyProbe         bool `json:"stall_verify_probe"`           // 饥饿低速时用 1 秒微探针验真防对端限速误切
	CloseStalledConnsOnBoost bool `json:"close_stalled_conns_on_boost"` // 仅精准断开卡顿拉流连接，让 4K 播放器 1 秒续播新节点

	TriggerOnHighTraffic   bool `json:"trigger_on_high_traffic"`
	HighTrafficKBps        int  `json:"high_traffic_kbps"`
	HighTrafficHoldSec     int  `json:"high_traffic_hold_sec"`
	TriggerOnCongestion    bool `json:"trigger_on_congestion"`
	CongestionMinKBps      int  `json:"congestion_min_kbps"`
	CongestionDelayMs      int  `json:"congestion_delay_ms"`
	CongestionFailCount    int  `json:"congestion_fail_count"`
	TriggerOnOutage        bool `json:"trigger_on_outage"`
	TriggerOnPeakHours     bool `json:"trigger_on_peak_hours"`
	CooldownMin            int  `json:"cooldown_min"`
	AutoReturnEnable       bool `json:"auto_return_enable"`
	ReturnBelowKBps        int  `json:"return_below_kbps"`
	ReturnIdleMin          int  `json:"return_idle_min"`
	CloseHeavyConnsOnBoost bool `json:"close_heavy_conns_on_boost"`
	HeavyConnMinMB         int  `json:"heavy_conn_min_mb"`
}

type SwitcherConfig struct {
	Enabled        bool         `json:"enabled"`
	DryRun         bool         `json:"dry_run"`
	ProbeIntervalS int          `json:"probe_interval_s"`
	Rules          []SwitchRule `json:"rules"`
}

type Config struct {
	OpenClash OpenClashSettings `json:"openclash"`
	Defaults  TestDefaults      `json:"defaults"`
	Schedules Schedules         `json:"schedules"`
	Switcher  SwitcherConfig    `json:"switcher"`
}

func Default() *Config {
	return &Config{
		OpenClash: OpenClashSettings{
			CorePath:   "/etc/openclash/core/clash_meta",
			ConfigPath: "",
		},
		Defaults: TestDefaults{
			SampleMode:       "per_region",
			DelayURL:         "https://www.gstatic.com/generate_204",
			DelayTimeoutMs:   3500,
			DelayConcurrency: 16,
			SpeedURL:         "https://speed.cloudflare.com/__down?bytes=50000000",
			SpeedSources: []SpeedSource{
				{ID: "cf50", Name: "Cloudflare 50MB（默认）", URL: "https://speed.cloudflare.com/__down?bytes=50000000"},
				{ID: "cf25", Name: "Cloudflare 25MB（省流量）", URL: "https://speed.cloudflare.com/__down?bytes=25000000"},
				{ID: "cachefly", Name: "CacheFly 100MB", URL: "https://cachefly.cachefly.net/100mb.test"},
			},
			SpeedDurationSec:  6,
			SpeedWarmupMs:     1500,
			SpeedMaxBytesMB:   30,
			EarlyStopEnable:   true,
			EarlyStopAfterMs:  2500,
			EarlyStopMinKBps:  512,
			UnlockConcurrency: 6,
			UnlockTimeoutSec:  6,
			SkipDeadNodes:     true,
			OffPeakStartHour:  0,
			OffPeakEndHour:    8,
			DayStartHour:      9,
			DayEndHour:        18,
			PeakStartHour:     19,
			PeakEndHour:       24,
			RetentionDays:     30,
		},
		Schedules: Schedules{
			Delay: DelaySchedule{
				Enabled:     false,
				IntervalMin: 30,
				SampleMode:  "all",
			},
			Bandwidth: BandwidthSchedule{
				Enabled:          false,
				Times:            []string{"04:00", "14:00", "21:30"},
				SampleMode:       "per_region",
				MaxNodes:         20,
				SpeedDurationSec: 4,
				SpeedMaxBytesMB:  15,
				DailyBudgetMB:    500,
			},
			Unlock: UnlockSchedule{
				Enabled:    false,
				Times:      []string{"04:30"},
				SampleMode: "per_region",
				CheckIP:    true,
				OpenAI:     true,
				Gemini:     true,
				Claude:     true,
				Netflix:    true,
				YouTube:    true,
			},
		},
		Switcher: SwitcherConfig{
			Enabled:        false,
			DryRun:         true,
			ProbeIntervalS: 30,
			Rules:          []SwitchRule{},
		},
	}
}

func (c *Config) Normalize() {
	def := Default()
	if strings.TrimSpace(c.OpenClash.CorePath) == "" {
		c.OpenClash.CorePath = def.OpenClash.CorePath
	}
	c.Defaults.SampleMode = NormalizeSampleMode(c.Defaults.SampleMode, def.Defaults.SampleMode)
	c.Schedules.Delay.SampleMode = NormalizeSampleMode(c.Schedules.Delay.SampleMode, "all")
	c.Schedules.Bandwidth.SampleMode = NormalizeSampleMode(c.Schedules.Bandwidth.SampleMode, "per_region")
	c.Schedules.Unlock.SampleMode = NormalizeSampleMode(c.Schedules.Unlock.SampleMode, "per_region")
	if strings.TrimSpace(c.Defaults.DelayURL) == "" {
		c.Defaults.DelayURL = def.Defaults.DelayURL
	}
	if c.Defaults.DelayTimeoutMs < 500 || c.Defaults.DelayTimeoutMs > 15000 {
		c.Defaults.DelayTimeoutMs = def.Defaults.DelayTimeoutMs
	}
	if c.Defaults.DelayConcurrency < 1 || c.Defaults.DelayConcurrency > 64 {
		c.Defaults.DelayConcurrency = def.Defaults.DelayConcurrency
	}
	if strings.TrimSpace(c.Defaults.SpeedURL) == "" {
		c.Defaults.SpeedURL = def.Defaults.SpeedURL
	}
	if len(c.Defaults.SpeedSources) == 0 {
		c.Defaults.SpeedSources = def.Defaults.SpeedSources
	}
	if c.Defaults.SpeedDurationSec < 2 || c.Defaults.SpeedDurationSec > 30 {
		c.Defaults.SpeedDurationSec = def.Defaults.SpeedDurationSec
	}
	if c.Defaults.SpeedWarmupMs < 0 || c.Defaults.SpeedWarmupMs >= c.Defaults.SpeedDurationSec*1000 {
		c.Defaults.SpeedWarmupMs = def.Defaults.SpeedWarmupMs
	}
	if c.Defaults.SpeedMaxBytesMB < 2 || c.Defaults.SpeedMaxBytesMB > 500 {
		c.Defaults.SpeedMaxBytesMB = def.Defaults.SpeedMaxBytesMB
	}
	if c.Defaults.EarlyStopAfterMs < 1000 || c.Defaults.EarlyStopAfterMs > 10000 {
		c.Defaults.EarlyStopAfterMs = def.Defaults.EarlyStopAfterMs
	}
	if c.Defaults.EarlyStopMinKBps < 50 || c.Defaults.EarlyStopMinKBps > 51200 {
		c.Defaults.EarlyStopMinKBps = def.Defaults.EarlyStopMinKBps
	}
	if c.Defaults.UnlockConcurrency < 1 || c.Defaults.UnlockConcurrency > 16 {
		c.Defaults.UnlockConcurrency = def.Defaults.UnlockConcurrency
	}
	if c.Defaults.UnlockTimeoutSec < 2 || c.Defaults.UnlockTimeoutSec > 20 {
		c.Defaults.UnlockTimeoutSec = def.Defaults.UnlockTimeoutSec
	}
	if c.Defaults.OffPeakStartHour < 0 || c.Defaults.OffPeakStartHour > 23 {
		c.Defaults.OffPeakStartHour = def.Defaults.OffPeakStartHour
	}
	if c.Defaults.OffPeakEndHour <= c.Defaults.OffPeakStartHour || c.Defaults.OffPeakEndHour > 24 {
		c.Defaults.OffPeakEndHour = def.Defaults.OffPeakEndHour
	}
	if c.Defaults.DayStartHour < 0 || c.Defaults.DayStartHour > 23 {
		c.Defaults.DayStartHour = def.Defaults.DayStartHour
	}
	if c.Defaults.DayEndHour <= c.Defaults.DayStartHour || c.Defaults.DayEndHour > 24 {
		c.Defaults.DayEndHour = def.Defaults.DayEndHour
	}
	if c.Defaults.PeakStartHour < 0 || c.Defaults.PeakStartHour > 23 {
		c.Defaults.PeakStartHour = def.Defaults.PeakStartHour
	}
	if c.Defaults.PeakEndHour <= c.Defaults.PeakStartHour || c.Defaults.PeakEndHour > 24 {
		c.Defaults.PeakEndHour = def.Defaults.PeakEndHour
	}
	if c.Defaults.RetentionDays < 3 || c.Defaults.RetentionDays > 365 {
		c.Defaults.RetentionDays = def.Defaults.RetentionDays
	}
	if c.Schedules.Delay.IntervalMin < 5 || c.Schedules.Delay.IntervalMin > 1440 {
		c.Schedules.Delay.IntervalMin = def.Schedules.Delay.IntervalMin
	}
	if len(c.Schedules.Bandwidth.Times) == 0 {
		c.Schedules.Bandwidth.Times = def.Schedules.Bandwidth.Times
	}
	if c.Schedules.Bandwidth.MaxNodes < 1 || c.Schedules.Bandwidth.MaxNodes > 200 {
		c.Schedules.Bandwidth.MaxNodes = def.Schedules.Bandwidth.MaxNodes
	}
	if c.Schedules.Bandwidth.SpeedDurationSec < 2 || c.Schedules.Bandwidth.SpeedDurationSec > 20 {
		c.Schedules.Bandwidth.SpeedDurationSec = def.Schedules.Bandwidth.SpeedDurationSec
	}
	if c.Schedules.Bandwidth.SpeedMaxBytesMB < 2 || c.Schedules.Bandwidth.SpeedMaxBytesMB > 200 {
		c.Schedules.Bandwidth.SpeedMaxBytesMB = def.Schedules.Bandwidth.SpeedMaxBytesMB
	}
	if c.Schedules.Bandwidth.DailyBudgetMB < 20 || c.Schedules.Bandwidth.DailyBudgetMB > 50000 {
		c.Schedules.Bandwidth.DailyBudgetMB = def.Schedules.Bandwidth.DailyBudgetMB
	}
	if len(c.Schedules.Unlock.Times) == 0 {
		c.Schedules.Unlock.Times = def.Schedules.Unlock.Times
	}
	if c.Switcher.ProbeIntervalS < 10 || c.Switcher.ProbeIntervalS > 300 {
		c.Switcher.ProbeIntervalS = 30
	}
	if c.Switcher.Rules == nil {
		c.Switcher.Rules = []SwitchRule{}
	}
	for i := range c.Switcher.Rules {
		r := &c.Switcher.Rules[i]
		switch strings.ToLower(strings.TrimSpace(r.Mode)) {
		case "load", "schedule", "hybrid":
			r.Mode = strings.ToLower(strings.TrimSpace(r.Mode))
		default:
			r.Mode = "load"
		}
		if r.ScheduleMode != "detailed" {
			r.ScheduleMode = "simple"
		}
		if strings.TrimSpace(r.SimplePeakStart) == "" {
			r.SimplePeakStart = "18:00"
		}
		if strings.TrimSpace(r.SimplePeakEnd) == "" {
			r.SimplePeakEnd = "24:00"
		}
		if r.StallMinGuaranteedKBps < 256 || r.StallMinGuaranteedKBps > 51200 {
			r.StallMinGuaranteedKBps = 1536
		}
		if r.StallHoldSec < 6 || r.StallHoldSec > 120 {
			r.StallHoldSec = 16
		}
		if r.StallDelayRatioPct < 150 || r.StallDelayRatioPct > 600 {
			r.StallDelayRatioPct = 250
		}
		if r.StallDelayDeltaMs < 40 || r.StallDelayDeltaMs > 2000 {
			r.StallDelayDeltaMs = 100
		}
		if r.HighTrafficKBps < 100 || r.HighTrafficKBps > 512000 {
			r.HighTrafficKBps = 2500
		}
		if r.HighTrafficHoldSec < 4 || r.HighTrafficHoldSec > 300 {
			r.HighTrafficHoldSec = 15
		}
		if r.CongestionMinKBps < 50 || r.CongestionMinKBps > 100000 {
			r.CongestionMinKBps = 300
		}
		if r.CongestionDelayMs < 80 || r.CongestionDelayMs > 5000 {
			r.CongestionDelayMs = 300
		}
		if r.CongestionFailCount < 1 || r.CongestionFailCount > 10 {
			r.CongestionFailCount = 2
		}
		if r.CooldownMin < 1 || r.CooldownMin > 120 {
			r.CooldownMin = 5
		}
		if r.ReturnBelowKBps < 10 || r.ReturnBelowKBps > 50000 {
			r.ReturnBelowKBps = 300
		}
		if r.ReturnIdleMin < 1 || r.ReturnIdleMin > 180 {
			r.ReturnIdleMin = 10
		}
		if r.HeavyConnMinMB < 1 || r.HeavyConnMinMB > 1024 {
			r.HeavyConnMinMB = 10
		}
	}
}

type Manager struct {
	mu   sync.RWMutex
	path string
	cfg  *Config
}

func NewManager(dataDir string) (*Manager, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{
		path: filepath.Join(dataDir, "config.json"),
		cfg:  Default(),
	}
	if data, err := os.ReadFile(m.path); err == nil {
		c := Default()
		if jsonErr := json.Unmarshal(data, c); jsonErr == nil {
			c.Normalize()
			m.cfg = c
		}
	} else if os.IsNotExist(err) {
		_ = m.Save(m.cfg)
	}
	return m, nil
}

func (m *Manager) Get() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	// Deep copy slices to avoid concurrent mutation
	b, _ := json.Marshal(m.cfg)
	var out Config
	_ = json.Unmarshal(b, &out)
	return out
}

func (m *Manager) Save(c *Config) error {
	c.Normalize()
	m.mu.Lock()
	defer m.mu.Unlock()
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.path); err != nil {
		return err
	}
	copyCfg := *c
	m.cfg = &copyCfg
	return nil
}

// ExtractProvider 从节点名或策略组名前缀自动识别服务商（如 【ProviderA】、[ProviderB] 等）
func ExtractProvider(name string) string {
	s := strings.TrimSpace(name)
	pairs := [][2]string{
		{"【", "】"},
		{"[", "]"},
		{"（", "）"},
		{"(", ")"},
	}
	for _, p := range pairs {
		if strings.HasPrefix(s, p[0]) {
			rest := strings.TrimPrefix(s, p[0])
			if idx := strings.Index(rest, p[1]); idx > 0 {
				tag := strings.TrimSpace(rest[:idx])
				if tag != "" {
					return tag
				}
			}
		}
	}
	return "默认"
}

// NormalizeSampleMode 规范化抽样测试类型
func NormalizeSampleMode(mode, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "all", "per_region", "per_provider":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		if fallback != "" {
			return fallback
		}
		return "all"
	}
}

// extractAlphaTokens 按非 ASCII 字母边界切分出纯字母词元（小写集合 + 原始全大写集合）
func extractAlphaTokens(raw string) (lowerSet map[string]bool, upperSet map[string]bool) {
	lowerSet = map[string]bool{}
	upperSet = map[string]bool{}
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		tok := raw[start:end]
		low := strings.ToLower(tok)
		lowerSet[low] = true
		if tok == strings.ToUpper(tok) {
			upperSet[tok] = true
		}
		start = -1
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			if start < 0 {
				start = i
			}
		} else {
			flush(i)
		}
	}
	flush(len(raw))
	return lowerSet, upperSet
}

// ExtractRegion 从节点名或所属地区策略组名识别规范化地区标签（国旗 > 中文/完整英文地名 > 严格词边界 ISO 代码）
func ExtractRegion(name string) string {
	trimmed := strings.TrimSpace(name)
	low := strings.ToLower(trimmed)
	type regionRule struct {
		label      string
		flags      []string
		phrases    []string
		codesAny   []string // 大小写不敏感、严格单词边界匹配的 ISO 2/3 字母码
		codesUpper []string // 仅匹配原始全大写单词边界的 2 字母码（防与英文虚词冲突）
	}
	rules := []regionRule{
		{"🇭🇰 香港", []string{"🇭🇰"}, []string{"香港", "hong kong", "hongkong"}, []string{"hk", "hkg"}, nil},
		{"🇹🇼 台湾", []string{"🇹🇼"}, []string{"台湾", "台灣", "taiwan", "台北", "高雄", "彰化", "taipei"}, []string{"tw", "twn"}, nil},
		{"🇯🇵 日本", []string{"🇯🇵"}, []string{"日本", "japan", "tokyo", "osaka", "东京", "大阪", "埼玉", "fukuoka"}, []string{"jp", "jpn"}, nil},
		{"🇸🇬 新加坡", []string{"🇸🇬"}, []string{"新加坡", "狮城", "singapore"}, []string{"sg", "sgp"}, nil},
		{"🇺🇸 美国", []string{"🇺🇸"}, []string{"美国", "美國", "united states", "america", "los angeles", "san jose", "seattle", "new york", "silicon", "dallas", "chicago", "phoenix", "ashburn", "miami", "las vegas", "oregon", "california"}, []string{"us", "usa"}, nil},
		{"🇰🇷 韩国", []string{"🇰🇷"}, []string{"韩国", "韓國", "korea", "seoul", "首尔", "春川"}, []string{"kr", "kor"}, nil},
		{"🇬🇧 英国", []string{"🇬🇧"}, []string{"英国", "英國", "united kingdom", "britain", "london", "伦敦", "manchester"}, []string{"uk", "gb", "gbr"}, nil},
		{"🇩🇪 德国", []string{"🇩🇪"}, []string{"德国", "德國", "germany", "frankfurt", "法兰克福", "berlin", "munich"}, []string{"de", "deu"}, nil},
		{"🇨🇦 加拿大", []string{"🇨🇦"}, []string{"加拿大", "canada", "toronto", "vancouver", "montreal", "多伦多", "温哥华"}, []string{"ca", "can"}, nil},
		{"🇦🇺 澳大利亚", []string{"🇦🇺"}, []string{"澳大利亚", "澳洲", "australia", "sydney", "melbourne", "悉尼", "墨尔本"}, []string{"au", "aus"}, nil},
		{"🇷🇺 俄罗斯", []string{"🇷🇺"}, []string{"俄罗斯", "俄国", "russia", "moscow", "莫斯科", "圣彼得堡"}, []string{"ru", "rus"}, nil},
		{"🇫🇷 法国", []string{"🇫🇷"}, []string{"法国", "法國", "france", "paris", "巴黎", "marseille"}, []string{"fr", "fra"}, nil},
		{"🇳🇱 荷兰", []string{"🇳🇱"}, []string{"荷兰", "荷蘭", "netherlands", "amsterdam", "阿姆斯特丹"}, []string{"nl", "nld"}, nil},
		{"🇮🇹 意大利", []string{"🇮🇹"}, []string{"意大利", "italy", "milan", "rome", "米兰"}, []string{"ita"}, []string{"IT"}},
		{"🇪🇸 西班牙", []string{"🇪🇸"}, []string{"西班牙", "spain", "madrid", "barcelona", "马德里"}, []string{"esp"}, []string{"ES"}},
		{"🇧🇷 巴西", []string{"🇧🇷"}, []string{"巴西", "brazil", "sao paulo", "圣保罗"}, []string{"br", "bra"}, nil},
		{"🇮🇳 印度", []string{"🇮🇳"}, []string{"印度", "india", "mumbai", "bangalore", "孟买"}, []string{"ind"}, []string{"IN"}},
		{"🇦🇷 阿根廷", []string{"🇦🇷"}, []string{"阿根廷", "argentina", "buenos aires"}, []string{"arg"}, []string{"AR"}},
		{"🇹🇷 土耳其", []string{"🇹🇷"}, []string{"土耳其", "turkey", "türkiye", "istanbul", "伊斯坦布尔"}, []string{"tur"}, []string{"TR"}},
		{"🇻🇳 越南", []string{"🇻🇳"}, []string{"越南", "vietnam", "ho chi minh", "hanoi"}, []string{"vn", "vnm"}, nil},
		{"🇲🇾 马来西亚", []string{"🇲🇾"}, []string{"马来", "马来西亚", "malaysia", "kuala lumpur", "吉隆坡"}, []string{"mys"}, []string{"MY"}},
		{"🇹🇭 泰国", []string{"🇹🇭"}, []string{"泰国", "thailand", "bangkok", "曼谷"}, []string{"th", "tha"}, nil},
		{"🇵🇭 菲律宾", []string{"🇵🇭"}, []string{"菲律宾", "philippines", "manila", "马尼拉"}, []string{"ph", "phl"}, nil},
		{"🇮🇩 印度尼西亚", []string{"🇮🇩"}, []string{"印度尼西亚", "印尼", "indonesia", "jakarta", "雅加达"}, []string{"idn"}, []string{"ID"}},
		{"🇮🇱 以色列", []string{"🇮🇱"}, []string{"以色列", "israel", "tel aviv"}, []string{"il", "isr"}, nil},
		{"🇨🇱 智利", []string{"🇨🇱"}, []string{"智利", "chile", "santiago"}, []string{"cl", "chl"}, nil},
		{"🇲🇴 澳门", []string{"🇲🇴"}, []string{"澳门", "澳門", "macau", "macao"}, []string{"mo", "mac"}, nil},
		{"🇿🇦 南非", []string{"🇿🇦"}, []string{"南非", "south africa", "johannesburg", "cape town", "约翰内斯堡"}, []string{"za", "zaf"}, nil},
		{"🇨🇭 瑞士", []string{"🇨🇭"}, []string{"瑞士", "switzerland", "zurich", "苏黎世"}, []string{"ch", "che"}, nil},
		{"🇸🇪 瑞典", []string{"🇸🇪"}, []string{"瑞典", "sweden", "stockholm", "斯德哥尔摩"}, []string{"se", "swe"}, nil},
		{"🇵🇱 波兰", []string{"🇵🇱"}, []string{"波兰", "poland", "warsaw", "华沙"}, []string{"pl", "pol"}, nil},
		{"🇮🇪 爱尔兰", []string{"🇮🇪"}, []string{"爱尔兰", "ireland", "dublin", "都柏林"}, []string{"ie", "irl"}, nil},
		{"🇺🇦 乌克兰", []string{"🇺🇦"}, []string{"乌克兰", "ukraine", "kyiv", "kiev"}, []string{"ua", "ukr"}, nil},
		{"🇦🇪 阿联酋", []string{"🇦🇪"}, []string{"阿联酋", "迪拜", "dubai", "uae", "emirates"}, []string{"ae", "are"}, nil},
		{"🇲🇽 墨西哥", []string{"🇲🇽"}, []string{"墨西哥", "mexico"}, []string{"mx", "mex"}, nil},
		{"🇳🇿 新西兰", []string{"🇳🇿"}, []string{"新西兰", "纽西兰", "new zealand", "auckland"}, []string{"nz", "nzl"}, nil},
		{"🇫🇮 芬兰", []string{"🇫🇮"}, []string{"芬兰", "finland", "helsinki", "赫尔辛基"}, []string{"fi", "fin"}, nil},
		{"🇳🇴 挪威", []string{"🇳🇴"}, []string{"挪威", "norway", "oslo"}, []string{"nor"}, []string{"NO"}},
		{"🇦🇹 奥地利", []string{"🇦🇹"}, []string{"奥地利", "austria", "vienna", "维也纳"}, []string{"aut"}, []string{"AT"}},
		{"🇨🇿 捷克", []string{"🇨🇿"}, []string{"捷克", "czech", "prague", "布拉格"}, []string{"cz", "cze"}, nil},
		{"🇸🇦 沙特", []string{"🇸🇦"}, []string{"沙特", "saudi", "riyadh"}, []string{"sa", "sau"}, nil},
		{"🇳🇬 尼日利亚", []string{"🇳🇬"}, []string{"尼日利亚", "nigeria", "lagos"}, []string{"ng", "nga"}, nil},
		{"🇪🇬 埃及", []string{"🇪🇬"}, []string{"埃及", "egypt", "cairo"}, []string{"eg", "egy"}, nil},
	}

	// 第 1 层：国旗 Emoji（最权威无歧义）
	for _, r := range rules {
		for _, fl := range r.flags {
			if strings.Contains(trimmed, fl) {
				return r.label
			}
		}
	}

	// 第 2 层：中文地名与完整英文国家/城市名
	for _, r := range rules {
		for _, p := range r.phrases {
			if strings.Contains(low, p) {
				return r.label
			}
		}
	}

	// 第 3 层：严格单词边界 ISO 代码匹配（彻底杜绝 AUS/RUS 命中 US 等子串误判）
	lowerTokens, upperTokens := extractAlphaTokens(trimmed)
	for _, r := range rules {
		for _, c := range r.codesAny {
			if lowerTokens[c] {
				return r.label
			}
		}
		for _, c := range r.codesUpper {
			if upperTokens[c] {
				return r.label
			}
		}
	}
	return "🌍 其他地区"
}

// ClassifyPeriod 将 0~23 小时归类为三时段：offpeak(闲时基准) / day(白天日常) / peak(晚高峰)
func ClassifyPeriod(hour int, def TestDefaults) string {
	if hour < 0 {
		hour = 0
	}
	if hour > 23 {
		hour = 23
	}
	if hour >= def.PeakStartHour && hour < def.PeakEndHour {
		return "peak"
	}
	if hour >= def.DayStartHour && hour < def.DayEndHour {
		return "day"
	}
	if hour >= def.OffPeakStartHour && hour < def.OffPeakEndHour {
		return "offpeak"
	}
	// 过渡小时（如 08:00、18:00）平滑归入相邻主段，确保 24 小时无遗漏
	if hour < def.DayStartHour {
		return "offpeak"
	}
	if hour < def.PeakStartHour {
		return "day"
	}
	return "peak"
}
