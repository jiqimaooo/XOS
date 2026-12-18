package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"xos-speedtest/internal/config"
	"xos-speedtest/internal/openclash"
	"xos-speedtest/internal/scheduler"
	"xos-speedtest/internal/storage"
	"xos-speedtest/internal/switcher"
	"xos-speedtest/internal/tester"
)

const Version = "1.0.0"

type Server struct {
	sockPath  string
	cfgMgr    *config.Manager
	ocClient  *openclash.Client
	runner    *tester.Runner
	store     *storage.Store
	sched     *scheduler.Scheduler
	sw        *switcher.Switcher
	startedAt int64
	httpSrv   *http.Server
	listener  net.Listener
}

func New(sockPath string, cfgMgr *config.Manager, ocClient *openclash.Client, runner *tester.Runner, store *storage.Store, sched *scheduler.Scheduler, sw *switcher.Switcher) *Server {
	s := &Server{
		sockPath:  sockPath,
		cfgMgr:    cfgMgr,
		ocClient:  ocClient,
		runner:    runner,
		store:     store,
		sched:     sched,
		sw:        sw,
		startedAt: time.Now().Unix(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc/", s.handleRPC)
	s.httpSrv = &http.Server{
		Handler:      mux,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
	}
	return s
}

func (s *Server) Start() error {
	if err := os.MkdirAll(filepath.Dir(s.sockPath), 0o755); err != nil {
		return err
	}
	_ = os.Remove(s.sockPath)
	ln, err := net.Listen("unix", s.sockPath)
	if err != nil {
		return err
	}
	// 仅 root 可访问该 Unix Socket（rpcd 以 root 身份运行）
	_ = os.Chmod(s.sockPath, 0o600)
	s.listener = ln
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	return nil
}

func (s *Server) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s.httpSrv.Shutdown(ctx)
	if s.listener != nil {
		_ = s.listener.Close()
	}
	_ = os.Remove(s.sockPath)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, msg string) {
	writeJSON(w, map[string]any{
		"ok":    false,
		"error": msg,
	})
}

func decodePayload(raw []byte, dst any) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "{}" {
		return nil
	}
	var env struct {
		Payload string `json:"payload"`
	}
	if json.Unmarshal(raw, &env) == nil && strings.TrimSpace(env.Payload) != "" {
		return json.Unmarshal([]byte(env.Payload), dst)
	}
	return json.Unmarshal(raw, dst)
}

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	method := strings.TrimPrefix(r.URL.Path, "/rpc/")
	body, _ := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	ctx := r.Context()

	switch method {
	case "ping":
		writeJSON(w, map[string]any{
			"ok":         true,
			"version":    Version,
			"started_at": s.startedAt,
			"running":    s.runner.IsRunning(),
		})

	case "get_overview":
		cfg := s.cfgMgr.Get()
		ov, err := s.ocClient.GetOverview(ctx, cfg.OpenClash)
		if err != nil {
			writeErr(w, err.Error())
			return
		}
		plans := s.store.ListPlans()
		activePlanID := ""
		for _, p := range plans {
			if p.Status == "running" {
				activePlanID = p.ID
				break
			}
		}
		writeJSON(w, map[string]any{
			"ok":                  true,
			"version":             Version,
			"daemon_started_at":   s.startedAt,
			"disk_bytes":          s.store.DiskUsageBytes(),
			"today_bw_bytes":      s.store.TodayBandwidthBytes(),
			"active_plan_id":      activePlanID,
			"openclash":           ov,
			"schedules_summary": map[string]bool{
				"delay":     cfg.Schedules.Delay.Enabled,
				"bandwidth": cfg.Schedules.Bandwidth.Enabled,
				"unlock":    cfg.Schedules.Unlock.Enabled,
			},
			"switcher_summary": map[string]any{
				"enabled": cfg.Switcher.Enabled,
				"dry_run": cfg.Switcher.DryRun,
				"rules":   len(cfg.Switcher.Rules),
			},
		})

	case "get_config":
		writeJSON(w, map[string]any{
			"ok":     true,
			"config": s.cfgMgr.Get(),
		})

	case "save_config":
		cur := s.cfgMgr.Get()
		if err := decodePayload(body, &cur); err != nil {
			writeErr(w, "配置格式无效: "+err.Error())
			return
		}
		if err := s.cfgMgr.Save(&cur); err != nil {
			writeErr(w, "保存配置失败: "+err.Error())
			return
		}
		writeJSON(w, map[string]any{
			"ok":     true,
			"config": s.cfgMgr.Get(),
		})

	case "start_test":
		var req tester.TestRequest
		if err := decodePayload(body, &req); err != nil {
			writeErr(w, "请求参数无效: "+err.Error())
			return
		}
		req.Trigger = "manual"
		if req.Period == "" {
			req.Period = config.ClassifyPeriod(time.Now().Hour(), s.cfgMgr.Get().Defaults)
		}
		runID, err := s.runner.Start(req)
		if err != nil {
			writeErr(w, err.Error())
			return
		}
		writeJSON(w, map[string]any{
			"ok":     true,
			"run_id": runID,
		})

	case "stop_test":
		stopped := s.runner.Stop()
		writeJSON(w, map[string]any{
			"ok":      true,
			"stopped": stopped,
		})

	case "get_live_status":
		writeJSON(w, map[string]any{
			"ok":       true,
			"snapshot": s.runner.Snapshot(),
		})

	case "apply_node":
		var req struct {
			Group string `json:"group"`
			Node  string `json:"node"`
		}
		if err := decodePayload(body, &req); err != nil {
			writeErr(w, "请求参数无效: "+err.Error())
			return
		}
		cfg := s.cfgMgr.Get()
		selected, err := s.ocClient.SelectNode(ctx, cfg.OpenClash, req.Group, req.Node)
		if err != nil {
			writeErr(w, err.Error())
			return
		}
		writeJSON(w, map[string]any{
			"ok":       true,
			"group":    req.Group,
			"node":     req.Node,
			"selected": selected,
		})

	case "list_runs":
		var req struct {
			Limit int `json:"limit"`
		}
		_ = decodePayload(body, &req)
		if req.Limit <= 0 {
			req.Limit = 40
		}
		writeJSON(w, map[string]any{
			"ok":   true,
			"runs": s.store.ListRuns(req.Limit),
		})

	case "get_run":
		var req struct {
			RunID string `json:"run_id"`
		}
		if err := decodePayload(body, &req); err != nil || req.RunID == "" {
			writeErr(w, "缺少 run_id")
			return
		}
		snap, err := s.store.GetRun(req.RunID)
		if err != nil {
			writeErr(w, "读取历史记录失败: "+err.Error())
			return
		}
		writeJSON(w, map[string]any{
			"ok":       true,
			"snapshot": snap,
		})

	case "delete_run":
		var req struct {
			RunID string `json:"run_id"`
		}
		if err := decodePayload(body, &req); err != nil || req.RunID == "" {
			writeErr(w, "缺少 run_id")
			return
		}
		if err := s.store.DeleteRun(req.RunID); err != nil {
			writeErr(w, "删除记录失败: "+err.Error())
			return
		}
		writeJSON(w, map[string]any{
			"ok":         true,
			"disk_bytes": s.store.DiskUsageBytes(),
		})

	case "clear_history":
		if err := s.store.ClearHistory(); err != nil {
			writeErr(w, err.Error())
			return
		}
		s.runner.ClearIdle()
		writeJSON(w, map[string]any{
			"ok":         true,
			"disk_bytes": s.store.DiskUsageBytes(),
		})

	case "clear_plans":
		removed, err := s.store.ClearFinishedPlans()
		if err != nil {
			writeErr(w, err.Error())
			return
		}
		writeJSON(w, map[string]any{
			"ok":         true,
			"removed":    removed,
			"disk_bytes": s.store.DiskUsageBytes(),
		})

	case "list_plans":
		writeJSON(w, map[string]any{
			"ok":    true,
			"plans": s.store.ListPlans(),
		})

	case "create_plan":
		var req storage.CreatePlanRequest
		if err := decodePayload(body, &req); err != nil {
			writeErr(w, "参数解析失败: "+err.Error())
			return
		}
		plan, err := s.store.CreatePlan(req)
		if err != nil {
			writeErr(w, err.Error())
			return
		}
		if req.RunImmediately {
			go s.sched.TriggerPlanImmediate(plan)
		}
		writeJSON(w, map[string]any{
			"ok":   true,
			"plan": plan,
		})

	case "control_plan":
		var req struct {
			PlanID string `json:"plan_id"`
			Action string `json:"action"` // "pause" | "resume" | "finish" | "delete"
		}
		if err := decodePayload(body, &req); err != nil || req.PlanID == "" {
			writeErr(w, "缺少 plan_id 或 action")
			return
		}
		switch req.Action {
		case "pause":
			p, err := s.store.UpdatePlan(req.PlanID, func(p *storage.ObservationPlan) {
				if p.Status == "running" {
					p.Status = "paused"
				}
			})
			if err != nil {
				writeErr(w, err.Error())
				return
			}
			writeJSON(w, map[string]any{"ok": true, "plan": p})
		case "resume":
			// 确认没有其他 running 计划
			for _, other := range s.store.ListPlans() {
				if other.ID != req.PlanID && other.Status == "running" {
					writeErr(w, "已有其他运行中的观测计划，请先暂停或结束")
					return
				}
			}
			p, err := s.store.UpdatePlan(req.PlanID, func(p *storage.ObservationPlan) {
				if p.Status == "paused" {
					p.Status = "running"
				}
			})
			if err != nil {
				writeErr(w, err.Error())
				return
			}
			writeJSON(w, map[string]any{"ok": true, "plan": p})
		case "finish":
			rep, err := s.sched.FinalizePlan(req.PlanID, "stopped")
			if err != nil {
				writeErr(w, err.Error())
				return
			}
			writeJSON(w, map[string]any{"ok": true, "report": rep})
		case "delete":
			if err := s.store.DeletePlan(req.PlanID); err != nil {
				writeErr(w, err.Error())
				return
			}
			writeJSON(w, map[string]any{"ok": true})
		default:
			writeErr(w, "不支持的操作: "+req.Action)
		}

	case "get_report":
		var req struct {
			PlanID          string `json:"plan_id"`
			Days            int    `json:"days"`
			IncludeMarkdown bool   `json:"include_markdown"`
		}
		_ = decodePayload(body, &req)
		cfg := s.cfgMgr.Get()
		var plan *storage.ObservationPlan
		if req.PlanID != "" {
			p, err := s.store.GetPlan(req.PlanID)
			if err != nil {
				writeErr(w, err.Error())
				return
			}
			plan = p
		}
		rep, err := s.store.BuildReport(plan, req.Days, cfg.Defaults, req.IncludeMarkdown)
		if err != nil {
			writeErr(w, err.Error())
			return
		}
		writeJSON(w, map[string]any{
			"ok":     true,
			"report": rep,
		})

	case "get_switcher_status":
		writeJSON(w, map[string]any{
			"ok":     true,
			"status": s.sw.Status(ctx),
		})

	case "save_switcher_config":
		var swCfg config.SwitcherConfig
		if err := decodePayload(body, &swCfg); err != nil {
			writeErr(w, "智能切流配置无效: "+err.Error())
			return
		}
		for i := range swCfg.Rules {
			if strings.TrimSpace(swCfg.Rules[i].ID) == "" {
				swCfg.Rules[i].ID = switcher.NewRuleID()
			}
			if strings.TrimSpace(swCfg.Rules[i].Name) == "" {
				swCfg.Rules[i].Name = swCfg.Rules[i].Group + " 智能切流"
			}
		}
		cur := s.cfgMgr.Get()
		cur.Switcher = swCfg
		if err := s.cfgMgr.Save(&cur); err != nil {
			writeErr(w, "保存失败: "+err.Error())
			return
		}
		writeJSON(w, map[string]any{
			"ok":     true,
			"status": s.sw.Status(ctx),
		})

	case "switcher_manual_action":
		var req struct {
			RuleID     string `json:"rule_id"`
			TargetMode string `json:"target_mode"`
		}
		if err := decodePayload(body, &req); err != nil || req.RuleID == "" {
			writeErr(w, "缺少 rule_id 或 target_mode")
			return
		}
		ev, err := s.sw.ManualSwitch(ctx, req.RuleID, req.TargetMode)
		if err != nil {
			writeErr(w, err.Error())
			return
		}
		writeJSON(w, map[string]any{
			"ok":    true,
			"event": ev,
		})

	case "clear_switcher_events":
		if err := s.sw.ClearEvents(); err != nil {
			writeErr(w, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true})

	default:
		writeErr(w, "unknown rpc method: "+method)
	}
}
