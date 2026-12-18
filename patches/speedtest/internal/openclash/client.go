package openclash

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
	"xos-speedtest/internal/config"
)

type RuntimeInfo struct {
	ConfigPath   string
	Controller   string
	Secret       string
	MixedPort    string
	CorePath     string
	CoreVersion  string
	OpenClashRun bool
}

type ProxyInfo struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Provider   string `json:"provider"`
	Region     string `json:"region"`
	LastDelay  int    `json:"last_delay"`
	IsInfoNode bool   `json:"is_info_node"`
}

type GroupInfo struct {
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Now        string   `json:"now"`
	All        []string `json:"all"`
	Selectable bool     `json:"selectable"`
	NodeCount  int      `json:"node_count"`
}

type Overview struct {
	Running         bool        `json:"running"`
	CoreVersion     string      `json:"core_version"`
	ConfigName      string      `json:"config_name"`
	TotalNodes      int         `json:"total_nodes"`
	Providers       []string    `json:"providers"`
	Groups          []GroupInfo `json:"groups"`
	SelectorGroups  []GroupInfo `json:"selector_groups"`
	Nodes           []ProxyInfo `json:"nodes"`
	Error           string      `json:"error,omitempty"`
}

type Client struct {
	httpClient *http.Client
}

func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{
			Timeout: 12 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        64,
				MaxIdleConnsPerHost: 64,
				IdleConnTimeout:     30 * time.Second,
			},
		},
	}
}

func uciGet(key string) string {
	cmd := exec.Command("uci", "-q", "get", key)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (c *Client) Discover(cfg config.OpenClashSettings) (*RuntimeInfo, error) {
	info := &RuntimeInfo{
		CorePath:  cfg.CorePath,
		MixedPort: uciGet("openclash.config.mixed_port"),
	}
	if info.CorePath == "" {
		info.CorePath = "/etc/openclash/core/clash_meta"
	}
	if info.MixedPort == "" {
		info.MixedPort = "7893"
	}

	// 发现当前运行配置路径
	candidates := []string{}
	if strings.TrimSpace(cfg.ConfigPath) != "" {
		candidates = append(candidates, strings.TrimSpace(cfg.ConfigPath))
	}
	if uciPath := uciGet("openclash.config.config_path"); uciPath != "" {
		base := filepath.Base(uciPath)
		candidates = append(candidates, filepath.Join("/etc/openclash", base), uciPath)
	}
	// 自动扫描 /etc/openclash/*.yaml 与 /etc/openclash/config/*.yaml
	if matches, err := filepath.Glob("/etc/openclash/*.yaml"); err == nil {
		candidates = append(candidates, matches...)
	}
	if matches, err := filepath.Glob("/etc/openclash/config/*.yaml"); err == nil {
		candidates = append(candidates, matches...)
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			info.ConfigPath = p
			break
		}
	}

	// 从 UCI 和运行配置中读取端口和 secret（仅存内存，严禁写入日志或返回前端）
	cnPort := uciGet("openclash.config.cn_port")
	if cnPort == "" {
		cnPort = "9090"
	}
	info.Controller = "http://127.0.0.1:" + cnPort
	info.Secret = uciGet("openclash.config.dashboard_password")

	if info.ConfigPath != "" {
		if raw, err := os.ReadFile(info.ConfigPath); err == nil {
			var doc struct {
				ExternalController string `yaml:"external-controller"`
				Secret             string `yaml:"secret"`
			}
			if yaml.Unmarshal(raw, &doc) == nil {
				if doc.ExternalController != "" {
					if idx := strings.LastIndex(doc.ExternalController, ":"); idx >= 0 {
						port := strings.TrimSpace(doc.ExternalController[idx+1:])
						if port != "" {
							info.Controller = "http://127.0.0.1:" + port
						}
					}
				}
				if doc.Secret != "" {
					info.Secret = doc.Secret
				}
			}
		}
	}

	// 检测核心控制器版本
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if ver, err := c.getVersion(ctx, info); err == nil {
		info.OpenClashRun = true
		info.CoreVersion = ver
	}
	return info, nil
}

func (c *Client) doControllerJSON(ctx context.Context, info *RuntimeInfo, method, path string, body any, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, info.Controller+path, reader)
	if err != nil {
		return 0, err
	}
	if info.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+info.Secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode >= 400 {
		return resp.StatusCode, fmt.Errorf("controller http %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

func (c *Client) getVersion(ctx context.Context, info *RuntimeInfo) (string, error) {
	var res struct {
		Version string `json:"version"`
		Meta    bool   `json:"meta"`
	}
	_, err := c.doControllerJSON(ctx, info, http.MethodGet, "/version", nil, &res)
	if err != nil {
		return "", err
	}
	return res.Version, nil
}

type apiProxyEntry struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Now     string   `json:"now"`
	All     []string `json:"all"`
	History []struct {
		Delay int `json:"delay"`
	} `json:"history"`
}

func isGroupType(t string) bool {
	switch strings.ToLower(t) {
	case "selector", "urltest", "fallback", "loadbalance", "relay", "smart":
		return true
	default:
		return false
	}
}

func isBuiltInType(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "direct", "reject", "rejectdrop", "compatible", "pass", "passrule", "dns":
		return true
	default:
		return false
	}
}

func isBuiltInName(name string) bool {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "DIRECT", "REJECT", "REJECT-DROP", "PASS", "PASS-RULE", "COMPATIBLE", "GLOBAL":
		return true
	default:
		return false
	}
}

func isInfoDisplayNode(name string) bool {
	keywords := []string{"剩余流量", "剩余:", "剩余：", "剩余 ", "套餐到期", "到期时间", "到期:", "到期：", "距离下次重置", "官网", "失联", "通知", "订阅信息", "公告", "Traffic", "Expire"}
	for _, kw := range keywords {
		if strings.Contains(name, kw) {
			return true
		}
	}
	return false
}

func (c *Client) GetOverview(ctx context.Context, cfg config.OpenClashSettings) (*Overview, error) {
	info, err := c.Discover(cfg)
	if err != nil {
		return nil, err
	}
	ov := &Overview{
		Running:     info.OpenClashRun,
		CoreVersion: info.CoreVersion,
	}
	if info.ConfigPath != "" {
		ov.ConfigName = filepath.Base(info.ConfigPath)
	}
	if !info.OpenClashRun {
		ov.Error = "未检测到运行中的 OpenClash 控制端口"
		return ov, nil
	}

	var resp struct {
		Proxies map[string]apiProxyEntry `json:"proxies"`
	}
	if _, err := c.doControllerJSON(ctx, info, http.MethodGet, "/proxies", nil, &resp); err != nil {
		ov.Error = "读取 OpenClash 节点列表失败: " + err.Error()
		return ov, nil
	}

	// 读取配置文件中的 proxy-groups 和 proxies 顺序，保证界面顺序与 OpenClash 一致
	groupOrder := map[string]int{}
	nodeOrder := map[string]int{}
	if info.ConfigPath != "" {
		if raw, err := os.ReadFile(info.ConfigPath); err == nil {
			var doc struct {
				Proxies     []struct{ Name string `yaml:"name"` } `yaml:"proxies"`
				ProxyGroups []struct{ Name string `yaml:"name"` } `yaml:"proxy-groups"`
			}
			if yaml.Unmarshal(raw, &doc) == nil {
				for i, p := range doc.Proxies {
					nodeOrder[p.Name] = i
				}
				for i, g := range doc.ProxyGroups {
					groupOrder[g.Name] = i
				}
			}
		}
	}

	nodeSet := map[string]bool{}
	providerSet := map[string]bool{}

	// 先扫描策略组名，为无前缀节点反推所属服务商（例如属于 【ProviderA】* 或 【ProviderB】* 策略组）
	inferredProvider := map[string]string{}
	for gName, gEntry := range resp.Proxies {
		if !isGroupType(gEntry.Type) {
			continue
		}
		gp := config.ExtractProvider(gName)
		if gp == "默认" {
			continue
		}
		for _, member := range gEntry.All {
			if _, exists := inferredProvider[member]; !exists {
				inferredProvider[member] = gp
			}
		}
	}

	for name, entry := range resp.Proxies {
		if isBuiltInName(name) || isBuiltInType(entry.Type) {
			continue
		}
		if isGroupType(entry.Type) {
			continue
		}
		lastDelay := 0
		if len(entry.History) > 0 {
			lastDelay = entry.History[len(entry.History)-1].Delay
		}
		prov := config.ExtractProvider(name)
		if prov == "默认" {
			if ip, ok := inferredProvider[name]; ok {
				prov = ip
			}
		}
		infoNode := isInfoDisplayNode(name)
		if !infoNode {
			providerSet[prov] = true
		}
		nodeSet[name] = true
		ov.Nodes = append(ov.Nodes, ProxyInfo{
			Name:       name,
			Type:       entry.Type,
			Provider:   prov,
			Region:     config.ExtractRegion(name),
			LastDelay:  lastDelay,
			IsInfoNode: infoNode,
		})
	}

	// 递归展开策略组实际包含的叶子节点
	var expandNodes func(groupName string, visited map[string]bool) []string
	expandNodes = func(groupName string, visited map[string]bool) []string {
		if visited[groupName] {
			return nil
		}
		visited[groupName] = true
		entry, ok := resp.Proxies[groupName]
		if !ok {
			return nil
		}
		var out []string
		seen := map[string]bool{}
		for _, item := range entry.All {
			if isBuiltInName(item) {
				continue
			}
			if nodeSet[item] {
				if !seen[item] {
					seen[item] = true
					out = append(out, item)
				}
				continue
			}
			if sub, ok := resp.Proxies[item]; ok && isGroupType(sub.Type) {
				for _, leaf := range expandNodes(item, visited) {
					if !seen[leaf] {
						seen[leaf] = true
						out = append(out, leaf)
					}
				}
			}
		}
		return out
	}

	for name, entry := range resp.Proxies {
		if name == "GLOBAL" || !isGroupType(entry.Type) {
			continue
		}
		leaves := expandNodes(name, map[string]bool{})
		gi := GroupInfo{
			Name:       name,
			Type:       entry.Type,
			Now:        entry.Now,
			All:        entry.All,
			Selectable: strings.EqualFold(entry.Type, "Selector"),
			NodeCount:  len(leaves),
		}
		ov.Groups = append(ov.Groups, gi)
		if gi.Selectable {
			ov.SelectorGroups = append(ov.SelectorGroups, gi)
		}
	}

	sort.Slice(ov.Nodes, func(i, j int) bool {
		oi, oki := nodeOrder[ov.Nodes[i].Name]
		oj, okj := nodeOrder[ov.Nodes[j].Name]
		if oki && okj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return ov.Nodes[i].Name < ov.Nodes[j].Name
	})

	sortGroups := func(gs []GroupInfo) {
		sort.Slice(gs, func(i, j int) bool {
			oi, oki := groupOrder[gs[i].Name]
			oj, okj := groupOrder[gs[j].Name]
			if oki && okj {
				return oi < oj
			}
			if oki != okj {
				return oki
			}
			return gs[i].Name < gs[j].Name
		})
	}
	sortGroups(ov.Groups)
	sortGroups(ov.SelectorGroups)
	// 将「订阅信息」类非业务 Selector 组挪到最后，避免默认选中
	sort.SliceStable(ov.SelectorGroups, func(i, j int) bool {
		infoI := strings.Contains(ov.SelectorGroups[i].Name, "订阅信息")
		infoJ := strings.Contains(ov.SelectorGroups[j].Name, "订阅信息")
		return !infoI && infoJ
	})

	for p := range providerSet {
		ov.Providers = append(ov.Providers, p)
	}
	sort.Strings(ov.Providers)
	ov.TotalNodes = len(ov.Nodes)
	return ov, nil
}

// ResolveGroupNodes 将 OpenClash 策略组递归展开为实际节点列表
func (c *Client) ResolveGroupNodes(ctx context.Context, cfg config.OpenClashSettings, groupName, provider, keyword string, excludeInfo bool) ([]ProxyInfo, error) {
	info, err := c.Discover(cfg)
	if err != nil {
		return nil, err
	}
	if !info.OpenClashRun {
		return nil, errors.New("OpenClash 未运行")
	}
	var resp struct {
		Proxies map[string]apiProxyEntry `json:"proxies"`
	}
	if _, err := c.doControllerJSON(ctx, info, http.MethodGet, "/proxies", nil, &resp); err != nil {
		return nil, err
	}

	ov, err := c.GetOverview(ctx, cfg)
	if err != nil {
		return nil, err
	}
	nodeMap := make(map[string]ProxyInfo, len(ov.Nodes))
	for _, n := range ov.Nodes {
		nodeMap[n.Name] = n
	}

	var candidates []ProxyInfo
	if strings.TrimSpace(groupName) == "" {
		candidates = ov.Nodes
	} else {
		seen := map[string]bool{}
		visited := map[string]bool{}
		var walk func(g string)
		walk = func(g string) {
			if visited[g] {
				return
			}
			visited[g] = true
			entry, ok := resp.Proxies[g]
			if !ok {
				return
			}
			for _, item := range entry.All {
				if isBuiltInName(item) {
					continue
				}
				if pi, ok := nodeMap[item]; ok {
					if !seen[item] {
						seen[item] = true
						candidates = append(candidates, pi)
					}
					continue
				}
				if sub, ok := resp.Proxies[item]; ok && isGroupType(sub.Type) {
					walk(item)
				}
			}
		}
		walk(groupName)
	}

	kw := strings.ToLower(strings.TrimSpace(keyword))
	prov := strings.TrimSpace(provider)
	var out []ProxyInfo
	for _, n := range candidates {
		if excludeInfo && n.IsInfoNode {
			continue
		}
		if prov != "" && n.Provider != prov {
			continue
		}
		if kw != "" && !strings.Contains(strings.ToLower(n.Name), kw) {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}

// LoadProxyDefs 从 OpenClash 运行配置提取目标节点（及 dialer-proxy 依赖）完整 YAML 定义
func (c *Client) LoadProxyDefs(cfg config.OpenClashSettings, targetNames []string) ([]map[string]any, error) {
	info, err := c.Discover(cfg)
	if err != nil {
		return nil, err
	}
	if info.ConfigPath == "" {
		return nil, errors.New("未找到 OpenClash 配置文件")
	}
	raw, err := os.ReadFile(info.ConfigPath)
	if err != nil {
		return nil, err
	}
	return ExtractProxyDefsFromYAML(raw, targetNames)
}

func ExtractProxyDefsFromYAML(raw []byte, targetNames []string) ([]map[string]any, error) {
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("解析 YAML 失败: %w", err)
	}
	allByName := make(map[string]map[string]any, len(doc.Proxies))
	for _, p := range doc.Proxies {
		name, _ := p["name"].(string)
		if name != "" {
			allByName[name] = p
		}
	}

	if len(targetNames) == 0 {
		out := make([]map[string]any, 0, len(doc.Proxies))
		for _, p := range doc.Proxies {
			name, _ := p["name"].(string)
			if name != "" {
				out = append(out, p)
			}
		}
		return out, nil
	}

	included := map[string]bool{}
	var result []map[string]any
	var addWithDeps func(name string)
	addWithDeps = func(name string) {
		if included[name] {
			return
		}
		p, ok := allByName[name]
		if !ok {
			return
		}
		included[name] = true
		if dp, ok := p["dialer-proxy"].(string); ok && dp != "" {
			addWithDeps(dp)
		}
		result = append(result, p)
	}
	for _, name := range targetNames {
		addWithDeps(name)
	}
	return result, nil
}

// ParseExternalInput 解析用户临时输入的外部 Clash YAML 或订阅 URL（绝不落盘存储）
func (c *Client) ParseExternalInput(ctx context.Context, cfg config.OpenClashSettings, rawInput string) ([]ProxyInfo, []map[string]any, error) {
	text := strings.TrimSpace(rawInput)
	if text == "" {
		return nil, nil, errors.New("外部订阅内容不能为空")
	}

	var rawYAML []byte
	if strings.HasPrefix(text, "http://") || strings.HasPrefix(text, "https://") {
		if strings.ContainsAny(text, "\r\n") {
			return nil, nil, errors.New("订阅链接应为单行 URL")
		}
		data, err := c.fetchSubscription(ctx, cfg, text)
		if err != nil {
			return nil, nil, err
		}
		rawYAML = data
	} else {
		rawYAML = []byte(text)
	}

	// 支持完整 Clash YAML 或裸节点列表（以 "- name:" 开头）
	defs, err := ExtractProxyDefsFromYAML(rawYAML, nil)
	if err != nil || len(defs) == 0 {
		var list []map[string]any
		if err2 := yaml.Unmarshal(rawYAML, &list); err2 == nil && len(list) > 0 {
			for _, p := range list {
				if name, _ := p["name"].(string); name != "" {
					defs = append(defs, p)
				}
			}
		}
	}
	if len(defs) == 0 {
		return nil, nil, errors.New("未解析到有效 Clash/Mihomo YAML 节点（请确认订阅返回 Clash YAML 格式或直接粘贴 proxies 节点片段）")
	}

	nodes := make([]ProxyInfo, 0, len(defs))
	for _, p := range defs {
		name, _ := p["name"].(string)
		ptype, _ := p["type"].(string)
		if name == "" {
			continue
		}
		nodes = append(nodes, ProxyInfo{
			Name:       name,
			Type:       ptype,
			Provider:   config.ExtractProvider(name),
			Region:     config.ExtractRegion(name),
			IsInfoNode: isInfoDisplayNode(name),
		})
	}
	return nodes, defs, nil
}

func (c *Client) fetchSubscription(ctx context.Context, cfg config.OpenClashSettings, subURL string) ([]byte, error) {
	doFetch := func(proxyURL string) ([]byte, error) {
		tr := &http.Transport{
			DisableKeepAlives: true,
		}
		if proxyURL != "" {
			u, err := url.Parse(proxyURL)
			if err == nil {
				tr.Proxy = http.ProxyURL(u)
			}
		}
		cli := &http.Client{Transport: tr, Timeout: 20 * time.Second}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, subURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "clash-verge/v2.0.0")
		resp, err := cli.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("订阅接口返回 HTTP %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	}

	if data, err := doFetch(""); err == nil && len(data) > 0 {
		return data, nil
	}
	info, _ := c.Discover(cfg)
	port := "7893"
	if info != nil && info.MixedPort != "" {
		port = info.MixedPort
	}
	return doFetch("http://127.0.0.1:" + port)
}

func (c *Client) TestDelay(ctx context.Context, info *RuntimeInfo, nodeName, testURL string, timeoutMs int) (int, error) {
	if !info.OpenClashRun {
		return 0, errors.New("OpenClash 未运行")
	}
	if timeoutMs <= 0 {
		timeoutMs = 3500
	}
	q := url.Values{}
	q.Set("url", testURL)
	q.Set("timeout", fmt.Sprintf("%d", timeoutMs))
	path := fmt.Sprintf("/proxies/%s/delay?%s", url.PathEscape(nodeName), q.Encode())

	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs+1500)*time.Millisecond)
	defer cancel()

	var res struct {
		Delay   int    `json:"delay"`
		Message string `json:"message"`
	}
	_, err := c.doControllerJSON(reqCtx, info, http.MethodGet, path, nil, &res)
	if err != nil {
		return 0, err
	}
	if res.Delay <= 0 {
		return 0, errors.New("timeout")
	}
	return res.Delay, nil
}

// SelectNode 切换 OpenClash 指定的 Selector 策略组到目标节点（支持直接包含节点或自动匹配节点所属的二级地区子组）
func (c *Client) SelectNode(ctx context.Context, cfg config.OpenClashSettings, groupName, nodeName string) (string, error) {
	if strings.TrimSpace(groupName) == "" || strings.TrimSpace(nodeName) == "" {
		return "", errors.New("策略组和节点名不能为空")
	}
	info, err := c.Discover(cfg)
	if err != nil {
		return "", err
	}
	if !info.OpenClashRun {
		return "", errors.New("OpenClash 未运行")
	}

	var allResp struct {
		Proxies map[string]apiProxyEntry `json:"proxies"`
	}
	if _, err := c.doControllerJSON(ctx, info, http.MethodGet, "/proxies", nil, &allResp); err != nil {
		return "", fmt.Errorf("读取 OpenClash 策略组失败: %w", err)
	}
	entry, ok := allResp.Proxies[groupName]
	if !ok {
		return "", fmt.Errorf("未找到策略组 %s", groupName)
	}
	if !strings.EqualFold(entry.Type, "Selector") {
		return "", fmt.Errorf("策略组 %s 类型为 %s，仅支持切换 Selector 类型组", groupName, entry.Type)
	}

	target := ""
	for _, item := range entry.All {
		if item == nodeName {
			target = nodeName
			break
		}
	}

	// 若目标 Selector 组由二级子组构成（如 🚀 Proxies / ♊ Gemini 包含 【ProviderA】🇯🇵 JP），优先匹配包含该节点且最具体的子组
	if target == "" {
		bestLen := 1 << 30
		for _, item := range entry.All {
			sub, exists := allResp.Proxies[item]
			if !exists || !isGroupType(sub.Type) {
				continue
			}
			for _, member := range sub.All {
				if member == nodeName {
					if len(sub.All) < bestLen {
						bestLen = len(sub.All)
						target = item
					}
					break
				}
			}
		}
	}

	if target == "" {
		return "", fmt.Errorf("节点 %s 及其所属子组均不在策略组 %s 的可选列表中", nodeName, groupName)
	}

	_, err = c.doControllerJSON(ctx, info, http.MethodPut, "/proxies/"+url.PathEscape(groupName), map[string]string{
		"name": target,
	}, nil)
	if err != nil {
		return "", err
	}
	return target, nil
}

// ConnectionEntry OpenClash /connections 中的单条活动连接信息
type ConnectionEntry struct {
	ID       string   `json:"id"`
	Upload   int64    `json:"upload"`
	Download int64    `json:"download"`
	Chains   []string `json:"chains"`
	Rule     string   `json:"rule"`
	Metadata struct {
		Host     string `json:"host"`
		SourceIP string `json:"sourceIP"`
	} `json:"metadata"`
}

type ConnectionsSnapshot struct {
	DownloadTotal int64             `json:"downloadTotal"`
	UploadTotal   int64             `json:"uploadTotal"`
	Connections   []ConnectionEntry `json:"connections"`
}

func (c *Client) GetConnections(ctx context.Context, info *RuntimeInfo) (*ConnectionsSnapshot, error) {
	if !info.OpenClashRun {
		return nil, errors.New("OpenClash 未运行")
	}
	var out ConnectionsSnapshot
	if _, err := c.doControllerJSON(ctx, info, http.MethodGet, "/connections", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CloseConnection(ctx context.Context, info *RuntimeInfo, connID string) error {
	if connID == "" || !info.OpenClashRun {
		return nil
	}
	_, err := c.doControllerJSON(ctx, info, http.MethodDelete, "/connections/"+url.PathEscape(connID), nil, nil)
	return err
}

// ProxySelection 查询指定 Selector 策略组的当前选中项及其最终落地叶子节点
type ProxySelection struct {
	Group      string
	Now        string
	LeafNode   string
	All        []string
	Selectable bool
}

func (c *Client) GetGroupSelections(ctx context.Context, info *RuntimeInfo) (map[string]ProxySelection, error) {
	if !info.OpenClashRun {
		return nil, errors.New("OpenClash 未运行")
	}
	var resp struct {
		Proxies map[string]apiProxyEntry `json:"proxies"`
	}
	if _, err := c.doControllerJSON(ctx, info, http.MethodGet, "/proxies", nil, &resp); err != nil {
		return nil, err
	}

	resolveLeaf := func(start string) string {
		cur := start
		visited := map[string]bool{}
		for cur != "" && !visited[cur] {
			visited[cur] = true
			e, ok := resp.Proxies[cur]
			if !ok || !isGroupType(e.Type) {
				return cur
			}
			if e.Now == "" {
				return cur
			}
			cur = e.Now
		}
		return cur
	}

	out := make(map[string]ProxySelection)
	for name, entry := range resp.Proxies {
		if !isGroupType(entry.Type) {
			continue
		}
		out[name] = ProxySelection{
			Group:      name,
			Now:        entry.Now,
			LeafNode:   resolveLeaf(entry.Now),
			All:        entry.All,
			Selectable: strings.EqualFold(entry.Type, "Selector"),
		}
	}
	return out, nil
}

// SelectDirect 直接将 Selector 组切换到其 all 列表中的精确目标项（零文件修改，纯内存 API）
func (c *Client) SelectDirect(ctx context.Context, info *RuntimeInfo, groupName, target string) error {
	if strings.TrimSpace(groupName) == "" || strings.TrimSpace(target) == "" {
		return errors.New("策略组和目标项不能为空")
	}
	if !info.OpenClashRun {
		return errors.New("OpenClash 未运行")
	}
	var entry apiProxyEntry
	if _, err := c.doControllerJSON(ctx, info, http.MethodGet, "/proxies/"+url.PathEscape(groupName), nil, &entry); err != nil {
		return fmt.Errorf("未找到策略组 %s: %w", groupName, err)
	}
	if !strings.EqualFold(entry.Type, "Selector") {
		return fmt.Errorf("策略组 %s 类型为 %s，仅支持切换 Selector 组", groupName, entry.Type)
	}
	found := false
	for _, item := range entry.All {
		if item == target {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("目标 %s 不在策略组 %s 的可选列表中", target, groupName)
	}
	_, err := c.doControllerJSON(ctx, info, http.MethodPut, "/proxies/"+url.PathEscape(groupName), map[string]string{
		"name": target,
	}, nil)
	return err
}
