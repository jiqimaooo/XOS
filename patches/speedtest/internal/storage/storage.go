package storage

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"xos-speedtest/internal/config"
	"xos-speedtest/internal/tester"
)

type RunSummary struct {
	RunID      string            `json:"run_id"`
	Trigger    string            `json:"trigger"`
	PlanID     string            `json:"plan_id,omitempty"`
	SourceMode string            `json:"source_mode"`
	Group      string            `json:"group,omitempty"`
	Provider   string            `json:"provider,omitempty"`
	Stage      string            `json:"stage"`
	StartedAt  int64             `json:"started_at"`
	FinishedAt int64             `json:"finished_at"`
	TotalNodes int               `json:"total_nodes"`
	AliveNodes int               `json:"alive_nodes"`
	TotalBytes int64             `json:"total_bytes"`
	TopNode    string            `json:"top_node,omitempty"`
	TopSpeed   int64             `json:"top_speed_bps"`
	Options    tester.RunOptions `json:"options"`
}

type SampleRecord struct {
	TS       int64  `json:"ts"`
	Hour     int    `json:"h"`
	Period   string `json:"pd,omitempty"` // "offpeak" | "day" | "peak"
	PlanID   string `json:"p,omitempty"`
	Trigger  string `json:"tr"`
	Node     string `json:"n"`
	Provider string `json:"pr"`
	DelayMs  int    `json:"d"` // >0 成功, -1 超时, 0 未测
	AvgBps   int64  `json:"avg,omitempty"`
	PeakBps  int64  `json:"pk,omitempty"`
	Bytes    int64  `json:"b,omitempty"`
	Country  string `json:"cc,omitempty"`
	OpenAI   string `json:"oa,omitempty"`
	Gemini   string `json:"gm,omitempty"`
	Claude   string `json:"cl,omitempty"`
	Netflix  string `json:"nf,omitempty"`
	YouTube  string `json:"yt,omitempty"`
}

type ObservationPlan struct {
	ID                    string            `json:"id"`
	Name                  string            `json:"name"`
	Status                string            `json:"status"` // "running" | "paused" | "completed" | "stopped"
	Days                  int               `json:"days"`
	StartedAt             int64             `json:"started_at"`
	EndAt                 int64             `json:"end_at"`
	Group                 string            `json:"group"`
	Provider              string            `json:"provider"`
	SampleMode            string            `json:"sample_mode"` // "all" | "per_region" | "per_provider"
	// 每日三时段打卡配置
	EnableOffPeak         bool              `json:"enable_offpeak"`
	OffPeakTime           string            `json:"offpeak_time"`
	EnableDay             bool              `json:"enable_day"`
	DayTime               string            `json:"day_time"`
	EnablePeak            bool              `json:"enable_peak"`
	PeakTime              string            `json:"peak_time"`
	RoundsPerSlot         int               `json:"rounds_per_slot"`
	// 可选连续延迟巡检
	EnableContinuousDelay bool              `json:"enable_continuous_delay"`
	DelayIntervalMin      int               `json:"delay_interval_min"`
	// 带宽与解锁选项
	EnableBandwidth       bool              `json:"enable_bandwidth"`
	BandwidthMaxNode      int               `json:"bandwidth_max_nodes"`
	BandwidthDurSec       int               `json:"bandwidth_duration_sec"`
	BandwidthMaxMB        int               `json:"bandwidth_max_mb"`
	EnableUnlock          bool              `json:"enable_unlock"`
	TotalBudgetMB         int               `json:"total_budget_mb"`
	UsedBytes             int64             `json:"used_bytes"`
	// 进度统计
	RoundsOffPeak         int               `json:"rounds_offpeak"`
	RoundsDay             int               `json:"rounds_day"`
	RoundsPeak            int               `json:"rounds_peak"`
	RoundsDelay           int               `json:"rounds_delay"`
	RoundsBandwidth       int               `json:"rounds_bandwidth"`
	RoundsUnlock          int               `json:"rounds_unlock"`
	LastDelayAt           int64             `json:"last_delay_at"`
	SlotRunsDone          map[string]int    `json:"slot_runs_done,omitempty"`
	LastSlotAt            map[string]int64  `json:"last_slot_at,omitempty"`
	ReportGenerated       bool              `json:"report_generated"`
}

type CreatePlanRequest struct {
	Name                  string `json:"name"`
	Days                  int    `json:"days"`
	Group                 string `json:"group"`
	Provider              string `json:"provider"`
	SampleMode            string `json:"sample_mode"`
	EnableOffPeak         *bool  `json:"enable_offpeak,omitempty"`
	OffPeakTime           string `json:"offpeak_time"`
	EnableDay             *bool  `json:"enable_day,omitempty"`
	DayTime               string `json:"day_time"`
	EnablePeak            *bool  `json:"enable_peak,omitempty"`
	PeakTime              string `json:"peak_time"`
	RoundsPerSlot         int    `json:"rounds_per_slot"`
	EnableContinuousDelay bool   `json:"enable_continuous_delay"`
	DelayIntervalMin      int    `json:"delay_interval_min"`
	EnableBandwidth       bool   `json:"enable_bandwidth"`
	BandwidthMaxNode      int    `json:"bandwidth_max_nodes"`
	BandwidthDurSec       int    `json:"bandwidth_duration_sec"`
	BandwidthMaxMB        int    `json:"bandwidth_max_mb"`
	EnableUnlock          bool   `json:"enable_unlock"`
	TotalBudgetMB         int    `json:"total_budget_mb"`
	RunImmediately        bool   `json:"run_immediately"`
}

type Store struct {
	mu          sync.Mutex
	dataDir     string
	runsDir     string
	reportsDir  string
	indexPath   string
	samplesPath string
	plansPath   string
}

func NewStore(dataDir string) (*Store, error) {
	s := &Store{
		dataDir:     dataDir,
		runsDir:     filepath.Join(dataDir, "runs"),
		reportsDir:  filepath.Join(dataDir, "reports"),
		indexPath:   filepath.Join(dataDir, "runs_index.json"),
		samplesPath: filepath.Join(dataDir, "samples.jsonl"),
		plansPath:   filepath.Join(dataDir, "plans.json"),
	}
	for _, d := range []string{s.dataDir, s.runsDir, s.reportsDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) SaveRun(snap tester.RunSnapshot, retentionDays int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 1. 仅手动测速或含带宽/解锁的批次保存完整明细（频繁纯延迟抽样仅写 samples.jsonl 以节省闪存）
	saveFull := snap.Trigger == "manual" || snap.Options.EnableSpeed || snap.Options.EnableOpenAI || snap.Options.EnableGemini || snap.Options.EnableNetflix
	if saveFull {
		raw, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		if err := writeAtomic(filepath.Join(s.runsDir, snap.RunID+".json"), raw); err != nil {
			return err
		}

		// 更新索引
		index := s.loadRunIndexLocked()
		topNode := ""
		var topSpeed int64
		for _, r := range snap.Results {
			if r.AvgSpeedBps > topSpeed {
				topSpeed = r.AvgSpeedBps
				topNode = r.Name
			}
		}
		summary := RunSummary{
			RunID:      snap.RunID,
			Trigger:    snap.Trigger,
			PlanID:     snap.PlanID,
			SourceMode: snap.SourceMode,
			Group:      snap.Group,
			Provider:   snap.Provider,
			Stage:      snap.Stage,
			StartedAt:  snap.StartedAt,
			FinishedAt: snap.FinishedAt,
			TotalNodes: snap.TotalNodes,
			AliveNodes: snap.AliveNodes,
			TotalBytes: snap.TotalBytes,
			TopNode:    topNode,
			TopSpeed:   topSpeed,
			Options:    snap.Options,
		}
		index = append([]RunSummary{summary}, index...)
		cutoff := time.Now().AddDate(0, 0, -retentionDays).Unix()
		kept := make([]RunSummary, 0, len(index))
		for i, item := range index {
			if i >= 120 || (retentionDays > 0 && item.StartedAt < cutoff) {
				_ = os.Remove(filepath.Join(s.runsDir, item.RunID+".json"))
				continue
			}
			kept = append(kept, item)
		}
		if idxRaw, err := json.MarshalIndent(kept, "", "  "); err == nil {
			_ = writeAtomic(s.indexPath, idxRaw)
		}
	}

	// 2. 外部临时订阅测速不混入主配置时间序列趋势
	if snap.SourceMode == "external" {
		return nil
	}

	// 3. 追加到 samples.jsonl
	f, err := os.OpenFile(s.samplesPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	w := bufio.NewWriter(f)
	now := time.Now()
	for _, r := range snap.Results {
		if r.Status == "pending" {
			continue
		}
		ts := r.TestedAt
		if ts == 0 {
			ts = now.Unix()
		}
		t := time.Unix(ts, 0)
		rec := SampleRecord{
			TS:       ts,
			Hour:     t.Hour(),
			Period:   snap.Period,
			PlanID:   snap.PlanID,
			Trigger:  snap.Trigger,
			Node:     r.Name,
			Provider: r.Provider,
			DelayMs:  r.DelayMs,
			AvgBps:   r.AvgSpeedBps,
			PeakBps:  r.PeakSpeedBps,
			Bytes:    r.BytesDownloaded,
			OpenAI:   r.Unlock.OpenAI.Status,
			Gemini:   r.Unlock.Gemini.Status,
			Claude:   r.Unlock.Claude.Status,
			Netflix:  r.Unlock.Netflix.Status,
			YouTube:  r.Unlock.YouTube.Status,
		}
		if r.IP != nil {
			rec.Country = r.IP.CountryCode
		}
		line, _ := json.Marshal(rec)
		_, _ = w.Write(line)
		_ = w.WriteByte('\n')
	}
	return w.Flush()
}

func (s *Store) loadRunIndexLocked() []RunSummary {
	raw, err := os.ReadFile(s.indexPath)
	if err != nil {
		return []RunSummary{}
	}
	var out []RunSummary
	if json.Unmarshal(raw, &out) != nil {
		return []RunSummary{}
	}
	return out
}

func (s *Store) ListRuns(limit int) []RunSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.loadRunIndexLocked()
	if limit > 0 && len(list) > limit {
		return list[:limit]
	}
	return list
}

func (s *Store) GetRun(runID string) (*tester.RunSnapshot, error) {
	if runID == "" || filepath.Base(runID) != runID {
		return nil, errors.New("invalid run_id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(filepath.Join(s.runsDir, runID+".json"))
	if err != nil {
		return nil, err
	}
	var snap tester.RunSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

func (s *Store) ReadSamples(sinceTS int64, planID string) ([]SampleRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readSamplesLocked(sinceTS, planID)
}

func (s *Store) readSamplesLocked(sinceTS int64, planID string) ([]SampleRecord, error) {
	f, err := os.Open(s.samplesPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []SampleRecord{}, nil
		}
		return nil, err
	}
	defer f.Close()

	var out []SampleRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var rec SampleRecord
		if json.Unmarshal(line, &rec) != nil {
			continue
		}
		if planID != "" && rec.PlanID != planID {
			continue
		}
		if sinceTS > 0 && rec.TS < sinceTS {
			continue
		}
		out = append(out, rec)
	}
	return out, nil
}

func (s *Store) TodayBandwidthBytes() int64 {
	now := time.Now()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	samples, err := s.ReadSamples(dayStart, "")
	if err != nil {
		return 0
	}
	var sum int64
	for _, rec := range samples {
		sum += rec.Bytes
	}
	return sum
}

func (s *Store) PruneOldSamples(retentionDays int) error {
	if retentionDays <= 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cutoff := time.Now().AddDate(0, 0, -retentionDays).Unix()
	// 保留尚未删除的计划关联样本
	plans := s.loadPlansLocked()
	activePlan := map[string]bool{}
	for _, p := range plans {
		activePlan[p.ID] = true
	}

	samples, err := s.readSamplesLocked(0, "")
	if err != nil {
		return err
	}
	tmp := s.samplesPath + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for _, rec := range samples {
		if rec.TS < cutoff && !(rec.PlanID != "" && activePlan[rec.PlanID]) {
			continue
		}
		b, _ := json.Marshal(rec)
		_, _ = w.Write(b)
		_ = w.WriteByte('\n')
	}
	_ = w.Flush()
	_ = f.Close()
	return os.Rename(tmp, s.samplesPath)
}

func (s *Store) DeleteRun(runID string) error {
	if runID == "" || filepath.Base(runID) != runID {
		return errors.New("invalid run_id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = os.Remove(filepath.Join(s.runsDir, runID+".json"))
	index := s.loadRunIndexLocked()
	kept := make([]RunSummary, 0, len(index))
	for _, item := range index {
		if item.RunID == runID {
			continue
		}
		kept = append(kept, item)
	}
	raw, err := json.MarshalIndent(kept, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.indexPath, raw)
}

func (s *Store) ClearHistory() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 保护正在运行中的观测计划样本不被误清空
	plans := s.loadPlansLocked()
	runningPlans := map[string]bool{}
	for _, p := range plans {
		if p.Status == "running" {
			runningPlans[p.ID] = true
		}
	}

	if len(runningPlans) == 0 {
		_ = os.Remove(s.samplesPath)
	} else if samples, err := s.readSamplesLocked(0, ""); err == nil {
		tmp := s.samplesPath + ".tmp"
		if f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600); err == nil {
			w := bufio.NewWriter(f)
			for _, rec := range samples {
				if rec.PlanID != "" && runningPlans[rec.PlanID] {
					b, _ := json.Marshal(rec)
					_, _ = w.Write(b)
					_ = w.WriteByte('\n')
				}
			}
			_ = w.Flush()
			_ = f.Close()
			_ = os.Rename(tmp, s.samplesPath)
		}
	}

	_ = os.Remove(s.indexPath)
	if entries, err := os.ReadDir(s.runsDir); err == nil {
		for _, e := range entries {
			_ = os.Remove(filepath.Join(s.runsDir, e.Name()))
		}
	}
	if entries, err := os.ReadDir(s.reportsDir); err == nil {
		for _, e := range entries {
			name := e.Name()
			planID := name
			if len(name) > 5 && name[len(name)-5:] == ".json" {
				planID = name[:len(name)-5]
			}
			if runningPlans[planID] {
				continue
			}
			_ = os.Remove(filepath.Join(s.reportsDir, name))
		}
	}
	return nil
}

func (s *Store) ClearFinishedPlans() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	plans := s.loadPlansLocked()
	kept := make([]ObservationPlan, 0, len(plans))
	removed := 0
	for _, p := range plans {
		if p.Status == "completed" || p.Status == "stopped" {
			_ = os.Remove(filepath.Join(s.reportsDir, p.ID+".json"))
			removed++
			continue
		}
		kept = append(kept, p)
	}
	if err := s.savePlansLocked(kept); err != nil {
		return 0, err
	}
	return removed, nil
}

func (s *Store) DiskUsageBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var total int64
	_ = filepath.Walk(s.dataDir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// --- 多天观测计划管理 ---

func newPlanID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return "plan-" + time.Now().Format("20060102-1504") + "-" + hex.EncodeToString(b)
}

func (s *Store) loadPlansLocked() []ObservationPlan {
	raw, err := os.ReadFile(s.plansPath)
	if err != nil {
		return []ObservationPlan{}
	}
	var out []ObservationPlan
	if json.Unmarshal(raw, &out) != nil {
		return []ObservationPlan{}
	}
	return out
}

func (s *Store) savePlansLocked(plans []ObservationPlan) error {
	raw, err := json.MarshalIndent(plans, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(s.plansPath, raw)
}

func (s *Store) ListPlans() []ObservationPlan {
	s.mu.Lock()
	defer s.mu.Unlock()
	plans := s.loadPlansLocked()
	sort.Slice(plans, func(i, j int) bool {
		return plans[i].StartedAt > plans[j].StartedAt
	})
	return plans
}

func (s *Store) GetPlan(id string) (*ObservationPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.loadPlansLocked() {
		if p.ID == id {
			cp := p
			return &cp, nil
		}
	}
	return nil, errors.New("未找到该观测计划")
}

func (s *Store) CreatePlan(req CreatePlanRequest) (*ObservationPlan, error) {
	if req.Days < 1 || req.Days > 30 {
		return nil, errors.New("观测周期需在 1~30 天之间")
	}
	enOff := true
	if req.EnableOffPeak != nil {
		enOff = *req.EnableOffPeak
	}
	enDay := true
	if req.EnableDay != nil {
		enDay = *req.EnableDay
	}
	enPeak := true
	if req.EnablePeak != nil {
		enPeak = *req.EnablePeak
	}
	if !enOff && !enDay && !enPeak && !req.EnableContinuousDelay {
		return nil, errors.New("请至少开启一个观测时段（建议必选晚高峰）")
	}
	if req.OffPeakTime == "" {
		req.OffPeakTime = "04:00"
	}
	if req.DayTime == "" {
		req.DayTime = "14:00"
	}
	if req.PeakTime == "" {
		req.PeakTime = "21:30"
	}
	if req.RoundsPerSlot < 1 || req.RoundsPerSlot > 3 {
		req.RoundsPerSlot = 1
	}
	if req.DelayIntervalMin < 5 {
		req.DelayIntervalMin = 30
	}
	if req.BandwidthMaxNode <= 0 {
		req.BandwidthMaxNode = 12
	}
	if req.BandwidthDurSec <= 0 {
		req.BandwidthDurSec = 4
	}
	if req.BandwidthMaxMB <= 0 {
		req.BandwidthMaxMB = 15
	}
	if req.TotalBudgetMB <= 0 {
		req.TotalBudgetMB = 800
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	plans := s.loadPlansLocked()
	for _, p := range plans {
		if p.Status == "running" {
			return nil, errors.New("当前已有正在运行的观测计划，请先暂停或结束现有计划")
		}
	}

	now := time.Now()
	name := req.Name
	if name == "" {
		name = now.Format("01-02") + " " + itoaSmall(req.Days) + "天三时段质量观测"
	}
	plan := ObservationPlan{
		ID:                    newPlanID(),
		Name:                  name,
		Status:                "running",
		Days:                  req.Days,
		StartedAt:             now.Unix(),
		EndAt:                 now.Add(time.Duration(req.Days) * 24 * time.Hour).Unix(),
		Group:                 req.Group,
		Provider:              req.Provider,
		SampleMode:            config.NormalizeSampleMode(req.SampleMode, "per_region"),
		EnableOffPeak:         enOff,
		OffPeakTime:           req.OffPeakTime,
		EnableDay:             enDay,
		DayTime:               req.DayTime,
		EnablePeak:            enPeak,
		PeakTime:              req.PeakTime,
		RoundsPerSlot:         req.RoundsPerSlot,
		EnableContinuousDelay: req.EnableContinuousDelay,
		DelayIntervalMin:      req.DelayIntervalMin,
		EnableBandwidth:       req.EnableBandwidth,
		BandwidthMaxNode:      req.BandwidthMaxNode,
		BandwidthDurSec:       req.BandwidthDurSec,
		BandwidthMaxMB:        req.BandwidthMaxMB,
		EnableUnlock:          req.EnableUnlock,
		TotalBudgetMB:         req.TotalBudgetMB,
		SlotRunsDone:          map[string]int{},
		LastSlotAt:            map[string]int64{},
	}
	plans = append([]ObservationPlan{plan}, plans...)
	if err := s.savePlansLocked(plans); err != nil {
		return nil, err
	}
	return &plan, nil
}

func (s *Store) UpdatePlan(id string, mutator func(p *ObservationPlan)) (*ObservationPlan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	plans := s.loadPlansLocked()
	for i := range plans {
		if plans[i].ID == id {
			mutator(&plans[i])
			if err := s.savePlansLocked(plans); err != nil {
				return nil, err
			}
			cp := plans[i]
			return &cp, nil
		}
	}
	return nil, errors.New("未找到该观测计划")
}

func (s *Store) DeletePlan(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	plans := s.loadPlansLocked()
	kept := make([]ObservationPlan, 0, len(plans))
	for _, p := range plans {
		if p.ID == id {
			_ = os.Remove(filepath.Join(s.reportsDir, id+".json"))
			continue
		}
		kept = append(kept, p)
	}
	return s.savePlansLocked(kept)
}

func (s *Store) SaveReportCache(planID string, report *EvaluationReport) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(s.reportsDir, planID+".json"), raw)
}

func itoaSmall(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
