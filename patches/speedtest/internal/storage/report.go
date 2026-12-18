package storage

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"xos-speedtest/internal/config"
)

type HourlyPoint struct {
	Hour         int     `json:"hour"`
	Samples      int     `json:"samples"`
	Availability float64 `json:"availability"` // 0~100
	AvgDelayMs   int     `json:"avg_delay_ms"`
	AvgSpeedBps  int64   `json:"avg_speed_bps"`
}

type PeriodSummary struct {
	Samples      int     `json:"samples"`
	Availability float64 `json:"availability"`
	AvgDelayMs   int     `json:"avg_delay_ms"`
	AvgSpeedBps  int64   `json:"avg_speed_bps"`
	PeakSpeedBps int64   `json:"peak_speed_bps"`
}

type ProviderReport struct {
	Provider         string  `json:"provider"`
	NodeCount        int     `json:"node_count"`
	Samples          int     `json:"samples"`
	Availability     float64 `json:"availability"`
	OffPeakDelayMs   int     `json:"offpeak_delay_ms"`
	DayDelayMs       int     `json:"day_delay_ms"`
	PeakDelayMs      int     `json:"peak_delay_ms"`
	PeakDeltaPct     float64 `json:"peak_delta_pct"`
	OffPeakSpeedBps  int64   `json:"offpeak_speed_bps"`
	DaySpeedBps      int64   `json:"day_speed_bps"`
	PeakSpeedBps     int64   `json:"peak_speed_bps"`
	AvgSpeedBps      int64   `json:"avg_speed_bps"`
	PeakRetentionPct float64 `json:"peak_retention_pct"` // 晚高峰速度保持率 (%)
	OpenAIRate       float64 `json:"openai_rate"`
	GeminiRate       float64 `json:"gemini_rate"`
	ClaudeRate       float64 `json:"claude_rate"`
	NetflixRate      float64 `json:"netflix_rate"`
	YouTubeRate      float64 `json:"youtube_rate"`
	CompositeScore   float64 `json:"composite_score"`
}

type NodeReport struct {
	Name             string  `json:"name"`
	Provider         string  `json:"provider"`
	Samples          int     `json:"samples"`
	SuccessCount     int     `json:"success_count"`
	Availability     float64 `json:"availability"`
	OffPeakDelayMs   int     `json:"offpeak_delay_ms"`
	DayDelayMs       int     `json:"day_delay_ms"`
	PeakDelayMs      int     `json:"peak_delay_ms"`
	P95DelayMs       int     `json:"p95_delay_ms"`
	PeakDeltaPct     float64 `json:"peak_delta_pct"`
	OffPeakSpeedBps  int64   `json:"offpeak_speed_bps"`
	DaySpeedBps      int64   `json:"day_speed_bps"`
	PeakSpeedBps     int64   `json:"peak_speed_bps"`
	AvgSpeedBps      int64   `json:"avg_speed_bps"`
	MaxSpeedBps      int64   `json:"max_speed_bps"`
	PeakRetentionPct float64 `json:"peak_retention_pct"` // 晚高峰速度保持率 (%)
	Tag              string  `json:"tag,omitempty"`      // "抗晚高峰主力" | "晚高峰掉速" | "高可用稳健"
	Country          string  `json:"country,omitempty"`
	OpenAI           string  `json:"openai,omitempty"`
	Gemini           string  `json:"gemini,omitempty"`
	Claude           string  `json:"claude,omitempty"`
	Netflix          string  `json:"netflix,omitempty"`
	YouTube          string  `json:"youtube,omitempty"`
	Score            float64 `json:"score"`
	WarningReason    string  `json:"warning_reason,omitempty"`
}

type EvaluationReport struct {
	Title                 string           `json:"title"`
	PlanID                string           `json:"plan_id,omitempty"`
	GeneratedAt           int64            `json:"generated_at"`
	WindowStart           int64            `json:"window_start"`
	WindowEnd             int64            `json:"window_end"`
	TotalSamples          int              `json:"total_samples"`
	TotalNodes            int              `json:"total_nodes"`
	TotalBytes            int64            `json:"total_bytes"`
	OverallAvail          float64          `json:"overall_availability"`
	OffPeak               PeriodSummary    `json:"offpeak"`
	Day                   PeriodSummary    `json:"day"`
	Peak                  PeriodSummary    `json:"peak"`
	PeakSpeedRetentionPct float64          `json:"peak_speed_retention_pct"`
	// 向后兼容字段
	DayAvgDelay  int              `json:"day_avg_delay_ms"`
	PeakAvgDelay int              `json:"peak_avg_delay_ms"`
	HasBandwidth bool             `json:"has_bandwidth"`
	HasUnlock    bool             `json:"has_unlock"`
	Hourly       []HourlyPoint    `json:"hourly"`
	Providers    []ProviderReport `json:"providers"`
	TopOverall   []NodeReport     `json:"top_overall"`
	TopOpenAI    []NodeReport     `json:"top_openai"`
	TopGemini    []NodeReport     `json:"top_gemini"`
	TopClaude    []NodeReport     `json:"top_claude"`
	TopStreaming []NodeReport     `json:"top_streaming"`
	Warnings     []NodeReport     `json:"warnings"`
	AllNodes     []NodeReport     `json:"all_nodes"`
	Markdown     string           `json:"markdown,omitempty"`
}

func percentile(vals []int, p float64) int {
	if len(vals) == 0 {
		return 0
	}
	cp := make([]int, len(vals))
	copy(cp, vals)
	sort.Ints(cp)
	idx := int(math.Ceil(float64(len(cp))*p)) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func avgInt(vals []int) int {
	if len(vals) == 0 {
		return 0
	}
	var sum int64
	for _, v := range vals {
		sum += int64(v)
	}
	return int(sum / int64(len(vals)))
}

func avgInt64(vals []int64) int64 {
	if len(vals) == 0 {
		return 0
	}
	var sum int64
	for _, v := range vals {
		sum += v
	}
	return sum / int64(len(vals))
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

type periodAgg struct {
	delayTotal int
	delayOk    int
	delays     []int
	speeds     []int64
	maxSpeed   int64
}

func (pa *periodAgg) add(delayMs int, avgBps, peakBps int64) {
	if delayMs != 0 {
		pa.delayTotal++
		if delayMs > 0 {
			pa.delayOk++
			pa.delays = append(pa.delays, delayMs)
		}
	}
	if avgBps > 0 {
		pa.speeds = append(pa.speeds, avgBps)
	}
	if peakBps > pa.maxSpeed {
		pa.maxSpeed = peakBps
	}
}

func (pa *periodAgg) summary() PeriodSummary {
	out := PeriodSummary{
		Samples:      pa.delayTotal,
		AvgDelayMs:   avgInt(pa.delays),
		AvgSpeedBps:  avgInt64(pa.speeds),
		PeakSpeedBps: pa.maxSpeed,
	}
	if out.Samples == 0 {
		out.Samples = len(pa.speeds)
	}
	if pa.delayTotal > 0 {
		out.Availability = round1(float64(pa.delayOk) * 100 / float64(pa.delayTotal))
	} else if len(pa.speeds) > 0 {
		out.Availability = 100
	}
	return out
}

func calcRetention(offBps, dayBps, peakBps int64) float64 {
	if peakBps <= 0 {
		return 0
	}
	base := offBps
	if base <= 0 {
		base = dayBps
	}
	if base <= 0 {
		return 0
	}
	pct := float64(peakBps) * 100 / float64(base)
	if pct > 150 {
		pct = 150
	}
	return round1(pct)
}

func (s *Store) BuildReport(plan *ObservationPlan, days int, def config.TestDefaults, includeMarkdown bool) (*EvaluationReport, error) {
	var samples []SampleRecord
	var err error
	title := ""
	var winStart, winEnd int64
	planID := ""

	if plan != nil {
		planID = plan.ID
		title = plan.Name + " · 三时段综合评估报告"
		winStart = plan.StartedAt
		winEnd = plan.EndAt
		if time.Now().Unix() < winEnd {
			winEnd = time.Now().Unix()
		}
		samples, err = s.ReadSamples(0, plan.ID)
	} else {
		if days <= 0 {
			days = 7
		}
		now := time.Now()
		winEnd = now.Unix()
		winStart = now.AddDate(0, 0, -days).Unix()
		title = fmt.Sprintf("近 %d 天三时段节点质量汇总报告", days)
		samples, err = s.ReadSamples(winStart, "")
	}
	if err != nil {
		return nil, err
	}

	rep := &EvaluationReport{
		Title:        title,
		PlanID:       planID,
		GeneratedAt:  time.Now().Unix(),
		WindowStart:  winStart,
		WindowEnd:    winEnd,
		TotalSamples: len(samples),
		Hourly:       make([]HourlyPoint, 24),
	}
	for h := 0; h < 24; h++ {
		rep.Hourly[h].Hour = h
	}

	type hourAgg struct {
		total   int
		ok      int
		delays  []int
		bwSum   int64
		bwCount int64
	}
	hAgg := make([]hourAgg, 24)

	type nodeAgg struct {
		provider   string
		delayTotal int
		delayOk    int
		allDelays  []int
		allSpeeds  []int64
		maxSpeed   int64
		offpeak    periodAgg
		day        periodAgg
		peak       periodAgg
		country    string
		openai     string
		gemini     string
		claude     string
		netflix    string
		youtube    string
	}
	nodes := map[string]*nodeAgg{}

	var allDelayTotal, allDelayOk int
	var globalOff, globalDay, globalPeak periodAgg

	for _, rec := range samples {
		rep.TotalBytes += rec.Bytes
		na, ok := nodes[rec.Node]
		if !ok {
			prov := rec.Provider
			if prov == "" {
				prov = config.ExtractProvider(rec.Node)
			}
			na = &nodeAgg{provider: prov}
			nodes[rec.Node] = na
		}

		h := rec.Hour
		if h < 0 || h > 23 {
			h = time.Unix(rec.TS, 0).Hour()
		}
		period := rec.Period
		if period != "offpeak" && period != "day" && period != "peak" {
			period = config.ClassifyPeriod(h, def)
		}

		if rec.DelayMs != 0 {
			na.delayTotal++
			allDelayTotal++
			hAgg[h].total++
			if rec.DelayMs > 0 {
				na.delayOk++
				allDelayOk++
				hAgg[h].ok++
				na.allDelays = append(na.allDelays, rec.DelayMs)
				hAgg[h].delays = append(hAgg[h].delays, rec.DelayMs)
			}
		}

		if rec.AvgBps > 0 {
			rep.HasBandwidth = true
			na.allSpeeds = append(na.allSpeeds, rec.AvgBps)
			hAgg[h].bwSum += rec.AvgBps
			hAgg[h].bwCount++
		}
		if rec.PeakBps > na.maxSpeed {
			na.maxSpeed = rec.PeakBps
		}

		switch period {
		case "offpeak":
			na.offpeak.add(rec.DelayMs, rec.AvgBps, rec.PeakBps)
			globalOff.add(rec.DelayMs, rec.AvgBps, rec.PeakBps)
		case "day":
			na.day.add(rec.DelayMs, rec.AvgBps, rec.PeakBps)
			globalDay.add(rec.DelayMs, rec.AvgBps, rec.PeakBps)
		default:
			na.peak.add(rec.DelayMs, rec.AvgBps, rec.PeakBps)
			globalPeak.add(rec.DelayMs, rec.AvgBps, rec.PeakBps)
		}

		if rec.Country != "" {
			na.country = rec.Country
		}
		if rec.OpenAI != "" {
			rep.HasUnlock = true
			na.openai = rec.OpenAI
		}
		if rec.Gemini != "" {
			rep.HasUnlock = true
			na.gemini = rec.Gemini
		}
		if rec.Claude != "" {
			rep.HasUnlock = true
			na.claude = rec.Claude
		}
		if rec.Netflix != "" {
			rep.HasUnlock = true
			na.netflix = rec.Netflix
		}
		if rec.YouTube != "" {
			rep.HasUnlock = true
			na.youtube = rec.YouTube
		}
	}

	if allDelayTotal > 0 {
		rep.OverallAvail = round1(float64(allDelayOk) * 100 / float64(allDelayTotal))
	}
	rep.OffPeak = globalOff.summary()
	rep.Day = globalDay.summary()
	rep.Peak = globalPeak.summary()
	rep.PeakSpeedRetentionPct = calcRetention(rep.OffPeak.AvgSpeedBps, rep.Day.AvgSpeedBps, rep.Peak.AvgSpeedBps)
	rep.DayAvgDelay = rep.Day.AvgDelayMs
	rep.PeakAvgDelay = rep.Peak.AvgDelayMs
	rep.TotalNodes = len(nodes)

	for h := 0; h < 24; h++ {
		rep.Hourly[h].Samples = hAgg[h].total
		if hAgg[h].total > 0 {
			rep.Hourly[h].Availability = round1(float64(hAgg[h].ok) * 100 / float64(hAgg[h].total))
			rep.Hourly[h].AvgDelayMs = avgInt(hAgg[h].delays)
		}
		if hAgg[h].bwCount > 0 {
			rep.Hourly[h].AvgSpeedBps = hAgg[h].bwSum / hAgg[h].bwCount
		}
	}

	// 计算基准最大速率用于归一化打分（优先按晚高峰速度基准，防止“白天龙晚上虫”混高分）
	var maxRefSpeed int64
	for _, na := range nodes {
		pSpd := avgInt64(na.peak.speeds)
		allSpd := avgInt64(na.allSpeeds)
		ref := pSpd
		if ref <= 0 {
			ref = allSpd
		}
		if ref > maxRefSpeed {
			maxRefSpeed = ref
		}
	}

	allNodeReports := make([]NodeReport, 0, len(nodes))
	for name, na := range nodes {
		var avail float64
		if na.delayTotal > 0 {
			avail = round1(float64(na.delayOk) * 100 / float64(na.delayTotal))
		} else if len(na.allSpeeds) > 0 {
			avail = 100
		}

		offDelay := avgInt(na.offpeak.delays)
		dayDelay := avgInt(na.day.delays)
		peakDelay := avgInt(na.peak.delays)
		allDelay := avgInt(na.allDelays)
		p95 := percentile(na.allDelays, 0.95)

		baseDelay := offDelay
		if baseDelay <= 0 {
			baseDelay = dayDelay
		}
		var peakDelta float64
		if baseDelay > 0 && peakDelay > 0 {
			peakDelta = round1(float64(peakDelay-baseDelay) * 100 / float64(baseDelay))
		}

		offSpeed := avgInt64(na.offpeak.speeds)
		daySpeed := avgInt64(na.day.speeds)
		peakSpeed := avgInt64(na.peak.speeds)
		avgSpeed := avgInt64(na.allSpeeds)
		retention := calcRetention(offSpeed, daySpeed, peakSpeed)

		// 晚高峰加权综合评分
		refDelay := peakDelay
		if refDelay <= 0 {
			refDelay = allDelay
		}
		delayScore := 0.0
		if refDelay > 0 {
			delayScore = math.Max(0, math.Min(100, (900.0-float64(refDelay))/8.0))
		}

		var score float64
		if rep.HasBandwidth && maxRefSpeed > 0 {
			if avgSpeed > 0 {
				refSpeed := peakSpeed
				if refSpeed <= 0 {
					refSpeed = avgSpeed
				}
				speedScore := math.Min(100, float64(refSpeed)*100/float64(maxRefSpeed))
				retBonus := math.Min(100, retention)
				if retention > 0 {
					score = avail*0.35 + speedScore*0.25 + retBonus*0.15 + delayScore*0.25
				} else {
					score = avail*0.40 + speedScore*0.35 + delayScore*0.25
				}
			} else {
				// 报告包含实测带宽数据时，未测过带宽的节点不享有 35% 带宽满分，避免仅测延迟节点反超高速实测节点
				score = avail*0.40 + delayScore*0.25
			}
		} else {
			score = avail*0.50 + delayScore*0.50
		}
		score = round1(score)

		tag := ""
		warn := ""
		if na.delayTotal >= 2 && avail < 70 {
			warn = fmt.Sprintf("可用率偏低 (%.1f%%)", avail)
		} else if retention > 0 && retention < 40 {
			tag = "白天龙晚上虫"
			warn = fmt.Sprintf("晚高峰严重掉速 (保持率 %.0f%%)", retention)
		} else if peakDelta > 80 && peakDelay > 250 {
			tag = "晚高峰拥堵"
			warn = fmt.Sprintf("晚高峰延迟暴涨 +%.0f%% (%dms)", peakDelta, peakDelay)
		} else if refDelay > 600 {
			warn = fmt.Sprintf("延迟过高 (%dms)", refDelay)
		} else if na.delayTotal > 0 && na.delayOk == 0 {
			warn = "全程超时不可用"
		} else if retention >= 75 && avail >= 90 && peakSpeed >= 5*1024*1024 {
			tag = "抗晚高峰主力"
		} else if rep.HasBandwidth && avgSpeed <= 0 && avail >= 80 {
			tag = "仅测延迟"
		} else if avail >= 95 && refDelay > 0 && refDelay <= 160 {
			tag = "低延迟稳健"
		}

		allNodeReports = append(allNodeReports, NodeReport{
			Name:             name,
			Provider:         na.provider,
			Samples:          na.delayTotal,
			SuccessCount:     na.delayOk,
			Availability:     avail,
			OffPeakDelayMs:   offDelay,
			DayDelayMs:       dayDelay,
			PeakDelayMs:      peakDelay,
			P95DelayMs:       p95,
			PeakDeltaPct:     peakDelta,
			OffPeakSpeedBps:  offSpeed,
			DaySpeedBps:      daySpeed,
			PeakSpeedBps:     peakSpeed,
			AvgSpeedBps:      avgSpeed,
			MaxSpeedBps:      na.maxSpeed,
			PeakRetentionPct: retention,
			Tag:              tag,
			Country:          na.country,
			OpenAI:           na.openai,
			Gemini:           na.gemini,
			Claude:           na.claude,
			Netflix:          na.netflix,
			YouTube:          na.youtube,
			Score:            score,
			WarningReason:    warn,
		})
	}

	sort.Slice(allNodeReports, func(i, j int) bool {
		if allNodeReports[i].Score != allNodeReports[j].Score {
			return allNodeReports[i].Score > allNodeReports[j].Score
		}
		if allNodeReports[i].PeakSpeedBps != allNodeReports[j].PeakSpeedBps {
			return allNodeReports[i].PeakSpeedBps > allNodeReports[j].PeakSpeedBps
		}
		return allNodeReports[i].AvgSpeedBps > allNodeReports[j].AvgSpeedBps
	})
	rep.AllNodes = allNodeReports

	// 服务商三时段横向 PK 聚合
	type provAgg struct {
		nodes        int
		samples      int
		availSum     float64
		offDelays    []int
		dayDelays    []int
		peakDelays   []int
		offSpeeds    []int64
		daySpeeds    []int64
		peakSpeeds   []int64
		allSpeeds    []int64
		scoreSum     float64
		oaYes, oaCnt int
		gmYes, gmCnt int
		clYes, clCnt int
		nfYes, nfCnt int
		ytYes, ytCnt int
	}
	provs := map[string]*provAgg{}
	for _, nr := range allNodeReports {
		pa, ok := provs[nr.Provider]
		if !ok {
			pa = &provAgg{}
			provs[nr.Provider] = pa
		}
		pa.nodes++
		pa.samples += nr.Samples
		pa.availSum += nr.Availability
		pa.scoreSum += nr.Score
		if nr.OffPeakDelayMs > 0 {
			pa.offDelays = append(pa.offDelays, nr.OffPeakDelayMs)
		}
		if nr.DayDelayMs > 0 {
			pa.dayDelays = append(pa.dayDelays, nr.DayDelayMs)
		}
		if nr.PeakDelayMs > 0 {
			pa.peakDelays = append(pa.peakDelays, nr.PeakDelayMs)
		}
		if nr.OffPeakSpeedBps > 0 {
			pa.offSpeeds = append(pa.offSpeeds, nr.OffPeakSpeedBps)
		}
		if nr.DaySpeedBps > 0 {
			pa.daySpeeds = append(pa.daySpeeds, nr.DaySpeedBps)
		}
		if nr.PeakSpeedBps > 0 {
			pa.peakSpeeds = append(pa.peakSpeeds, nr.PeakSpeedBps)
		}
		if nr.AvgSpeedBps > 0 {
			pa.allSpeeds = append(pa.allSpeeds, nr.AvgSpeedBps)
		}
		if nr.OpenAI != "" {
			pa.oaCnt++
			if nr.OpenAI == "yes" {
				pa.oaYes++
			}
		}
		if nr.Gemini != "" {
			pa.gmCnt++
			if nr.Gemini == "yes" {
				pa.gmYes++
			}
		}
		if nr.Claude != "" {
			pa.clCnt++
			if nr.Claude == "yes" {
				pa.clYes++
			}
		}
		if nr.Netflix != "" {
			pa.nfCnt++
			if nr.Netflix == "yes" {
				pa.nfYes++
			}
		}
		if nr.YouTube != "" {
			pa.ytCnt++
			if nr.YouTube == "yes" {
				pa.ytYes++
			}
		}
	}

	pct := func(a, b int) float64 {
		if b == 0 {
			return 0
		}
		return round1(float64(a) * 100 / float64(b))
	}
	for name, pa := range provs {
		offD := avgInt(pa.offDelays)
		dayD := avgInt(pa.dayDelays)
		peakD := avgInt(pa.peakDelays)
		baseD := offD
		if baseD <= 0 {
			baseD = dayD
		}
		delta := 0.0
		if baseD > 0 && peakD > 0 {
			delta = round1(float64(peakD-baseD) * 100 / float64(baseD))
		}
		offS := avgInt64(pa.offSpeeds)
		dayS := avgInt64(pa.daySpeeds)
		peakS := avgInt64(pa.peakSpeeds)
		rep.Providers = append(rep.Providers, ProviderReport{
			Provider:         name,
			NodeCount:        pa.nodes,
			Samples:          pa.samples,
			Availability:     round1(pa.availSum / float64(pa.nodes)),
			OffPeakDelayMs:   offD,
			DayDelayMs:       dayD,
			PeakDelayMs:      peakD,
			PeakDeltaPct:     delta,
			OffPeakSpeedBps:  offS,
			DaySpeedBps:      dayS,
			PeakSpeedBps:     peakS,
			AvgSpeedBps:      avgInt64(pa.allSpeeds),
			PeakRetentionPct: calcRetention(offS, dayS, peakS),
			OpenAIRate:       pct(pa.oaYes, pa.oaCnt),
			GeminiRate:       pct(pa.gmYes, pa.gmCnt),
			ClaudeRate:       pct(pa.clYes, pa.clCnt),
			NetflixRate:      pct(pa.nfYes, pa.nfCnt),
			YouTubeRate:      pct(pa.ytYes, pa.ytCnt),
			CompositeScore:   round1(pa.scoreSum / float64(pa.nodes)),
		})
	}
	sort.Slice(rep.Providers, func(i, j int) bool {
		return rep.Providers[i].CompositeScore > rep.Providers[j].CompositeScore
	})

	for _, nr := range allNodeReports {
		if len(rep.TopOverall) < 10 && nr.Availability >= 85 && nr.Score > 0 {
			rep.TopOverall = append(rep.TopOverall, nr)
		}
		if len(rep.TopOpenAI) < 6 && nr.OpenAI == "yes" && nr.Availability >= 80 {
			rep.TopOpenAI = append(rep.TopOpenAI, nr)
		}
		if len(rep.TopGemini) < 6 && nr.Gemini == "yes" && nr.Availability >= 80 {
			rep.TopGemini = append(rep.TopGemini, nr)
		}
		if len(rep.TopClaude) < 6 && nr.Claude == "yes" && nr.Availability >= 80 {
			rep.TopClaude = append(rep.TopClaude, nr)
		}
		if len(rep.TopStreaming) < 6 && nr.Netflix == "yes" && nr.YouTube == "yes" && nr.Availability >= 80 {
			rep.TopStreaming = append(rep.TopStreaming, nr)
		}
		if nr.WarningReason != "" {
			rep.Warnings = append(rep.Warnings, nr)
		}
	}
	sort.Slice(rep.Warnings, func(i, j int) bool {
		return rep.Warnings[i].Availability < rep.Warnings[j].Availability
	})
	if len(rep.Warnings) > 20 {
		rep.Warnings = rep.Warnings[:20]
	}

	if includeMarkdown {
		rep.Markdown = RenderReportMarkdown(rep)
	}
	return rep, nil
}

func formatSpeed(bps int64) string {
	if bps <= 0 {
		return "-"
	}
	mb := float64(bps) / (1024 * 1024)
	if mb >= 1 {
		return fmt.Sprintf("%.2f MB/s", mb)
	}
	return fmt.Sprintf("%.0f KB/s", float64(bps)/1024)
}

func formatDelay(ms int) string {
	if ms <= 0 {
		return "-"
	}
	return fmt.Sprintf("%dms", ms)
}

func formatBytes(b int64) string {
	if b <= 0 {
		return "0 KB"
	}
	gb := float64(b) / (1024 * 1024 * 1024)
	if gb >= 1 {
		return fmt.Sprintf("%.2f GB", gb)
	}
	mb := float64(b) / (1024 * 1024)
	if mb >= 1 {
		return fmt.Sprintf("%.1f MB", mb)
	}
	return fmt.Sprintf("%.1f KB", float64(b)/1024)
}

func escapeMDCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", `\|`)
	return s
}

func RenderReportMarkdown(r *EvaluationReport) string {
	var sb strings.Builder
	sb.WriteString("# " + r.Title + "\n\n")
	sb.WriteString(fmt.Sprintf("- **观测时段**：`%s` ~ `%s`\n",
		time.Unix(r.WindowStart, 0).Format("2006-01-02 15:04"),
		time.Unix(r.WindowEnd, 0).Format("2006-01-02 15:04")))
	sb.WriteString(fmt.Sprintf("- **报告生成时间**：`%s`\n", time.Unix(r.GeneratedAt, 0).Format("2006-01-02 15:04:05")))
	sb.WriteString(fmt.Sprintf("- **样本统计**：覆盖 **%d** 个节点，共 **%d** 条样本，综合可用率 **%.1f%%**，累计消耗流量 **%s**\n\n",
		r.TotalNodes, r.TotalSamples, r.OverallAvail, formatBytes(r.TotalBytes)))

	sb.WriteString("## 一、每日三时段全网汇总对比\n\n")
	sb.WriteString("| 时段 | 样本数 | 可用率 | 平均延迟 | 平均下载速度 | 峰值下载 |\n")
	sb.WriteString("|---|---:|---:|---:|---:|---:|\n")
	sb.WriteString(fmt.Sprintf("| 🌙 闲时基准 | %d | %.1f%% | %s | %s | %s |\n",
		r.OffPeak.Samples, r.OffPeak.Availability, formatDelay(r.OffPeak.AvgDelayMs), formatSpeed(r.OffPeak.AvgSpeedBps), formatSpeed(r.OffPeak.PeakSpeedBps)))
	sb.WriteString(fmt.Sprintf("| ☀️ 白天日常 | %d | %.1f%% | %s | %s | %s |\n",
		r.Day.Samples, r.Day.Availability, formatDelay(r.Day.AvgDelayMs), formatSpeed(r.Day.AvgSpeedBps), formatSpeed(r.Day.PeakSpeedBps)))
	sb.WriteString(fmt.Sprintf("| 🔥 晚高峰（核心） | %d | %.1f%% | %s | %s | %s |\n\n",
		r.Peak.Samples, r.Peak.Availability, formatDelay(r.Peak.AvgDelayMs), formatSpeed(r.Peak.AvgSpeedBps), formatSpeed(r.Peak.PeakSpeedBps)))
	if r.PeakSpeedRetentionPct > 0 {
		sb.WriteString(fmt.Sprintf("> **全网晚高峰速度保持率**：**%.1f%%**（晚高峰均速 ÷ 基准时段均速）\n\n", r.PeakSpeedRetentionPct))
	}

	if len(r.Providers) > 0 {
		sb.WriteString("## 二、服务商三时段横向 PK\n\n")
		sb.WriteString("| 服务商 | 节点数 | 可用率 | 闲时延迟/均速 | 白天延迟/均速 | 晚高峰延迟/均速 | 晚高峰保持率 | 综合分 |\n")
		sb.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|\n")
		for _, p := range r.Providers {
			retStr := "-"
			if p.PeakRetentionPct > 0 {
				retStr = fmt.Sprintf("%.1f%%", p.PeakRetentionPct)
			}
			sb.WriteString(fmt.Sprintf("| %s | %d | %.1f%% | %s / %s | %s / %s | %s / %s | %s | **%.1f** |\n",
				escapeMDCell(p.Provider), p.NodeCount, p.Availability,
				formatDelay(p.OffPeakDelayMs), formatSpeed(p.OffPeakSpeedBps),
				formatDelay(p.DayDelayMs), formatSpeed(p.DaySpeedBps),
				formatDelay(p.PeakDelayMs), formatSpeed(p.PeakSpeedBps),
				retStr, p.CompositeScore))
		}
		sb.WriteString("\n")
	}

	writeNodeTable := func(heading string, list []NodeReport) {
		if len(list) == 0 {
			return
		}
		sb.WriteString("## " + heading + "\n\n")
		sb.WriteString("| 排名 | 节点 | 服务商 | 可用率 | 闲时(延迟/速) | 白天(延迟/速) | 晚高峰(延迟/速) | 保持率 | 标签 | 综合分 |\n")
		sb.WriteString("|---:|---|---|---:|---:|---:|---:|---:|---|---:|\n")
		for i, n := range list {
			retStr := "-"
			if n.PeakRetentionPct > 0 {
				retStr = fmt.Sprintf("%.0f%%", n.PeakRetentionPct)
			}
			tag := n.Tag
			if tag == "" {
				tag = "-"
			}
			sb.WriteString(fmt.Sprintf("| %d | %s | %s | %.1f%% | %s/%s | %s/%s | %s/%s | %s | %s | **%.1f** |\n",
				i+1, escapeMDCell(n.Name), escapeMDCell(n.Provider), n.Availability,
				formatDelay(n.OffPeakDelayMs), formatSpeed(n.OffPeakSpeedBps),
				formatDelay(n.DayDelayMs), formatSpeed(n.DaySpeedBps),
				formatDelay(n.PeakDelayMs), formatSpeed(n.PeakSpeedBps),
				retStr, escapeMDCell(tag), n.Score))
		}
		sb.WriteString("\n")
	}

	writeNodeTable("三、黄金主力推荐榜（晚高峰加权 Top 10）", r.TopOverall)
	writeNodeTable("四、OpenAI 专线推荐", r.TopOpenAI)
	writeNodeTable("五、Gemini 专线推荐", r.TopGemini)
	writeNodeTable("六、Claude 专线推荐", r.TopClaude)
	writeNodeTable("七、流媒体专线推荐（Netflix + YouTube）", r.TopStreaming)

	if len(r.Warnings) > 0 {
		sb.WriteString("## 八、异常 / 避雷节点警示\n\n")
		sb.WriteString("| 节点 | 服务商 | 可用率 | 晚高峰延迟 | 晚高峰速度 | 异常说明 |\n")
		sb.WriteString("|---|---|---:|---:|---:|---|\n")
		for _, n := range r.Warnings {
			sb.WriteString(fmt.Sprintf("| %s | %s | %.1f%% | %s | %s | %s |\n",
				escapeMDCell(n.Name), escapeMDCell(n.Provider), n.Availability, formatDelay(n.PeakDelayMs), formatSpeed(n.PeakSpeedBps), escapeMDCell(n.WarningReason)))
		}
		sb.WriteString("\n")
	}

	sb.WriteString("---\n*本报告由 XOS 节点测速工具自动生成，不含任何节点地址、密钥或订阅链接。*\n")
	return sb.String()
}
