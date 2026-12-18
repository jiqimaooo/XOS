package tester

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"xos-speedtest/internal/sandbox"
)

const browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

type IPInfo struct {
	IP          string `json:"ip"`
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	City        string `json:"city,omitempty"`
	Org         string `json:"org,omitempty"`
	ASN         string `json:"asn,omitempty"`
}

type UnlockItem struct {
	Status string `json:"status"` // "yes" | "originals" | "no" | "err" | ""
	Region string `json:"region,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type UnlockResult struct {
	OpenAI  UnlockItem `json:"openai"`
	Gemini  UnlockItem `json:"gemini"`
	Claude  UnlockItem `json:"claude"`
	Netflix UnlockItem `json:"netflix"`
	YouTube UnlockItem `json:"youtube"`
}

func newSOCKS5Client(proxyAddr string, timeout time.Duration, followRedirect bool) *http.Client {
	tr := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return sandbox.DialSOCKS5(ctx, proxyAddr, addr)
		},
		TLSHandshakeTimeout: 6 * time.Second,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
	}
	cli := &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
	if !followRedirect {
		cli.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return cli
}

func fetchBody(ctx context.Context, cli *http.Client, targetURL string, maxBytes int64, extraHeaders map[string]string) (int, http.Header, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, nil, "", err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	resp, err := cli.Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	return resp.StatusCode, resp.Header, string(b), nil
}

func parseCloudflareTrace(body string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(body, "\n") {
		if idx := strings.Index(line, "="); idx > 0 {
			out[strings.TrimSpace(line[:idx])] = strings.TrimSpace(line[idx+1:])
		}
	}
	return out
}

// ProbeIPInfo 探测节点落地 IP、归属地与 ASN/ISP（多源兜底，优先 Cloudflare Speed Meta 零限流带 ASN）
func ProbeIPInfo(ctx context.Context, proxyAddr string, timeout time.Duration) *IPInfo {
	cli := newSOCKS5Client(proxyAddr, timeout, true)

	// 源 1: Cloudflare Speed Meta（全球边缘 HTTPS、免 token、零限流、完整返回 IP/国家/城市/ASN/Org）
	cfHdrs := map[string]string{
		"Referer": "https://speed.cloudflare.com/",
		"Origin":  "https://speed.cloudflare.com",
	}
	if code, _, body, err := fetchBody(ctx, cli, "https://speed.cloudflare.com/meta", 16*1024, cfHdrs); err == nil && code == 200 {
		var r struct {
			ClientIP       string      `json:"clientIp"`
			Country        string      `json:"country"`
			City           string      `json:"city"`
			ASN            json.Number `json:"asn"`
			ASOrganization string      `json:"asOrganization"`
		}
		dec := json.NewDecoder(strings.NewReader(body))
		dec.UseNumber()
		if dec.Decode(&r) == nil && r.ClientIP != "" {
			asnStr := strings.TrimSpace(r.ASN.String())
			if asnStr != "" && asnStr != "0" && !strings.HasPrefix(strings.ToUpper(asnStr), "AS") {
				asnStr = "AS" + asnStr
			} else if asnStr == "0" {
				asnStr = ""
			}
			cc := strings.ToUpper(strings.TrimSpace(r.Country))
			return &IPInfo{
				IP:          r.ClientIP,
				Country:     cc,
				CountryCode: cc,
				City:        r.City,
				Org:         strings.TrimSpace(r.ASOrganization),
				ASN:         asnStr,
			}
		}
	}

	// 源 2: ip-api.com（稳定高可用，带完整国家/城市/ASN/ISP）
	if code, _, body, err := fetchBody(ctx, cli, "http://ip-api.com/json/?fields=status,country,countryCode,city,isp,org,as,query", 16*1024, nil); err == nil && code == 200 {
		var r struct {
			Status      string `json:"status"`
			Query       string `json:"query"`
			Country     string `json:"country"`
			CountryCode string `json:"countryCode"`
			City        string `json:"city"`
			ISP         string `json:"isp"`
			Org         string `json:"org"`
			AS          string `json:"as"`
		}
		if json.Unmarshal([]byte(body), &r) == nil && r.Status == "success" && r.Query != "" {
			asn, asOrg := splitASNOrg(r.AS)
			org := strings.TrimSpace(r.Org)
			if org == "" {
				org = strings.TrimSpace(r.ISP)
			}
			if org == "" {
				org = asOrg
			}
			return &IPInfo{
				IP:          r.Query,
				Country:     r.Country,
				CountryCode: strings.ToUpper(r.CountryCode),
				City:        r.City,
				Org:         org,
				ASN:         asn,
			}
		}
	}

	// 源 3: ipwho.is（备选）
	if code, _, body, err := fetchBody(ctx, cli, "https://ipwho.is/", 16*1024, nil); err == nil && code == 200 {
		var r struct {
			Success     bool   `json:"success"`
			IP          string `json:"ip"`
			Country     string `json:"country"`
			CountryCode string `json:"country_code"`
			City        string `json:"city"`
			Connection  struct {
				ASN int    `json:"asn"`
				Org string `json:"org"`
				ISP string `json:"isp"`
			} `json:"connection"`
		}
		if json.Unmarshal([]byte(body), &r) == nil && r.Success && r.IP != "" {
			org := r.Connection.Org
			if org == "" {
				org = r.Connection.ISP
			}
			asn := ""
			if r.Connection.ASN > 0 {
				asn = "AS" + itoa(r.Connection.ASN)
			}
			return &IPInfo{
				IP:          r.IP,
				Country:     r.Country,
				CountryCode: strings.ToUpper(r.CountryCode),
				City:        r.City,
				Org:         org,
				ASN:         asn,
			}
		}
	}

	// 源 4: ipinfo.io（备选）
	if code, _, body, err := fetchBody(ctx, cli, "https://ipinfo.io/json", 16*1024, nil); err == nil && code == 200 {
		var r struct {
			IP      string `json:"ip"`
			City    string `json:"city"`
			Country string `json:"country"`
			Org     string `json:"org"`
		}
		if json.Unmarshal([]byte(body), &r) == nil && r.IP != "" {
			asn, org := splitASNOrg(r.Org)
			return &IPInfo{
				IP:          r.IP,
				Country:     r.Country,
				CountryCode: strings.ToUpper(r.Country),
				City:        r.City,
				Org:         org,
				ASN:         asn,
			}
		}
	}

	// 源 5: Cloudflare trace 保底
	if code, _, body, err := fetchBody(ctx, cli, "https://www.cloudflare.com/cdn-cgi/trace", 4096, nil); err == nil && code == 200 {
		kv := parseCloudflareTrace(body)
		if kv["ip"] != "" {
			return &IPInfo{
				IP:          kv["ip"],
				CountryCode: strings.ToUpper(kv["loc"]),
				Country:     strings.ToUpper(kv["loc"]),
			}
		}
	}
	return nil
}

func splitASNOrg(s string) (string, string) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "AS") {
		if idx := strings.Index(s, " "); idx > 0 {
			return s[:idx], strings.TrimSpace(s[idx+1:])
		}
		return s, ""
	}
	return "", s
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func isInSet(code string, list []string) bool {
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, x := range list {
		if code == x {
			return true
		}
	}
	return false
}

// ProbeOpenAI 轻量探测 OpenAI / ChatGPT 地区可达性
func ProbeOpenAI(ctx context.Context, proxyAddr string, timeout time.Duration) UnlockItem {
	cli := newSOCKS5Client(proxyAddr, timeout, false)
	region := ""
	if code, _, body, err := fetchBody(ctx, cli, "https://chatgpt.com/cdn-cgi/trace", 4096, nil); err == nil && code == 200 {
		kv := parseCloudflareTrace(body)
		region = strings.ToUpper(kv["loc"])
	}

	unsupported := []string{"CN", "HK", "MO", "RU", "BY", "KP", "IR", "SY", "CU"}
	if region != "" && isInSet(region, unsupported) {
		return UnlockItem{Status: "no", Region: region, Detail: "地区不支持"}
	}

	code, _, body, err := fetchBody(ctx, cli, "https://api.openai.com/v1/models", 8192, nil)
	if err != nil {
		return UnlockItem{Status: "err", Region: region, Detail: "连接失败"}
	}
	low := strings.ToLower(body)
	if strings.Contains(low, "unsupported_country_region_territory") {
		return UnlockItem{Status: "no", Region: region, Detail: "地区不支持"}
	}
	if code == 401 {
		// 401 且未提示地区封锁，说明 API 入口正常可达
		return UnlockItem{Status: "yes", Region: region, Detail: "可用"}
	}
	if code == 403 {
		return UnlockItem{Status: "no", Region: region, Detail: "风控/403"}
	}
	if code >= 200 && code < 400 {
		return UnlockItem{Status: "yes", Region: region, Detail: "可用"}
	}
	return UnlockItem{Status: "err", Region: region, Detail: "HTTP " + itoa(code)}
}

// ProbeGemini 轻量探测 Google Gemini 地区可达性
func ProbeGemini(ctx context.Context, proxyAddr string, timeout time.Duration) UnlockItem {
	cli := newSOCKS5Client(proxyAddr, timeout, true)
	code, _, body, err := fetchBody(ctx, cli, "https://gemini.google.com/", 128*1024, map[string]string{
		"Accept": "text/html,application/xhtml+xml",
	})
	if err != nil {
		return UnlockItem{Status: "err", Detail: "连接失败"}
	}
	low := strings.ToLower(body)
	region := extractRegexGroup(body, `"(?:countryCode|gl)":"([A-Z]{2})"`)
	if strings.Contains(low, "isn't currently supported in your country") ||
		strings.Contains(low, "is not available in your country") ||
		strings.Contains(low, "gemini.google.com/unavailable") {
		return UnlockItem{Status: "no", Region: region, Detail: "地区不支持"}
	}
	if code == 200 && (strings.Contains(body, "45631641") || strings.Contains(low, "gemini") || strings.Contains(low, "bard")) {
		// 进一步验证 CN/HK 常见阻断特征
		if region == "CN" || region == "HK" || region == "MO" {
			return UnlockItem{Status: "no", Region: region, Detail: "地区不支持"}
		}
		return UnlockItem{Status: "yes", Region: region, Detail: "可用"}
	}
	if code == 403 {
		return UnlockItem{Status: "no", Region: region, Detail: "地区/风控拦截"}
	}
	return UnlockItem{Status: "no", Region: region, Detail: "不可用"}
}

// ProbeClaude 轻量探测 Anthropic Claude 地区可达性（结合 trace 地区码与 API 入口响应）
func ProbeClaude(ctx context.Context, proxyAddr string, timeout time.Duration) UnlockItem {
	cli := newSOCKS5Client(proxyAddr, timeout, false)
	region := ""
	if code, _, body, err := fetchBody(ctx, cli, "https://claude.ai/cdn-cgi/trace", 4096, nil); err == nil && code == 200 {
		kv := parseCloudflareTrace(body)
		region = strings.ToUpper(kv["loc"])
	}
	unsupported := []string{"CN", "HK", "MO", "RU", "BY", "KP", "IR", "SY", "CU"}
	if region != "" && isInSet(region, unsupported) {
		return UnlockItem{Status: "no", Region: region, Detail: "地区不支持"}
	}

	code, _, body, err := fetchBody(ctx, cli, "https://api.anthropic.com/v1/messages", 8192, nil)
	if err != nil {
		return UnlockItem{Status: "err", Region: region, Detail: "连接失败"}
	}
	low := strings.ToLower(body)
	if strings.Contains(low, "not available") || strings.Contains(low, "unsupported") || strings.Contains(low, "country") {
		return UnlockItem{Status: "no", Region: region, Detail: "地区不支持"}
	}
	// 无 Key 访问标准 REST API 端点返回 401/405/400 说明入口与地区正常可达
	if code == 401 || code == 405 || code == 400 || (code >= 200 && code < 400) {
		return UnlockItem{Status: "yes", Region: region, Detail: "可用"}
	}
	if code == 403 {
		return UnlockItem{Status: "no", Region: region, Detail: "地区/403拦截"}
	}
	return UnlockItem{Status: "err", Region: region, Detail: "HTTP " + itoa(code)}
}

// ProbeNetflix 区分完整解锁 / 仅自制剧 / 不可用
func ProbeNetflix(ctx context.Context, proxyAddr string, timeout time.Duration) UnlockItem {
	cli := newSOCKS5Client(proxyAddr, timeout, false)
	// 非自制剧：绝命毒师 70143836
	code1, hdr1, body1, err := fetchBody(ctx, cli, "https://www.netflix.com/title/70143836", 16*1024, nil)
	if err != nil {
		return UnlockItem{Status: "err", Detail: "连接失败"}
	}
	region := extractNetflixRegion(hdr1, body1)
	if code1 == 200 || (code1 >= 300 && code1 < 400 && !strings.Contains(strings.ToLower(hdr1.Get("Location")), "notfound")) {
		return UnlockItem{Status: "yes", Region: region, Detail: "完整解锁"}
	}
	// 再测自制剧：怪奇物语 80057281
	code2, hdr2, body2, err2 := fetchBody(ctx, cli, "https://www.netflix.com/title/80057281", 16*1024, nil)
	if err2 != nil {
		return UnlockItem{Status: "err", Detail: "连接失败"}
	}
	if region == "" {
		region = extractNetflixRegion(hdr2, body2)
	}
	if code2 == 200 || (code2 >= 300 && code2 < 400) {
		return UnlockItem{Status: "originals", Region: region, Detail: "仅自制剧"}
	}
	return UnlockItem{Status: "no", Region: region, Detail: "不可用"}
}

func extractNetflixRegion(hdr http.Header, body string) string {
	loc := hdr.Get("X-Originating-URL")
	if loc == "" {
		loc = hdr.Get("Location")
	}
	if m := regexp.MustCompile(`netflix\.com/([a-zA-Z]{2})(?:-[a-zA-Z]+)?/`).FindStringSubmatch(loc); len(m) == 2 {
		return strings.ToUpper(m[1])
	}
	if r := extractRegexGroup(body, `"country":"([A-Z]{2})"`); r != "" {
		return r
	}
	return ""
}

// ProbeYouTube 检测 YouTube Premium 区域以及是否送中
func ProbeYouTube(ctx context.Context, proxyAddr string, timeout time.Duration) UnlockItem {
	cli := newSOCKS5Client(proxyAddr, timeout, true)
	code, _, body, err := fetchBody(ctx, cli, "https://www.youtube.com/premium", 160*1024, map[string]string{
		"Accept-Language": "en-US,en;q=0.9",
	})
	if err != nil {
		return UnlockItem{Status: "err", Detail: "连接失败"}
	}
	if code >= 400 {
		return UnlockItem{Status: "err", Detail: "HTTP " + itoa(code)}
	}
	region := extractRegexGroup(body, `"INNERTUBE_CONTEXT_GL":"([A-Z]{2})"`)
	if region == "" {
		region = extractRegexGroup(body, `"countryCode":"([A-Z]{2})"`)
	}
	if region == "CN" {
		return UnlockItem{Status: "no", Region: "CN", Detail: "送中(CN)"}
	}
	if strings.Contains(body, "YouTube Premium is not available in your country") {
		return UnlockItem{Status: "no", Region: region, Detail: "地区不支持"}
	}
	if region != "" {
		return UnlockItem{Status: "yes", Region: region, Detail: "正常(" + region + ")"}
	}
	return UnlockItem{Status: "yes", Detail: "可用"}
}

func extractRegexGroup(body, pattern string) string {
	re := regexp.MustCompile(pattern)
	if m := re.FindStringSubmatch(body); len(m) >= 2 {
		return strings.ToUpper(m[1])
	}
	return ""
}
