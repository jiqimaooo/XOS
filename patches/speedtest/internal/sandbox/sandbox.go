package sandbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	BandwidthSlotName = "__ST_BW__"
)

type Slot struct {
	Name      string
	ProxyAddr string
	mu        sync.Mutex
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.max > 0 && b.buf.Len() >= b.max {
		return len(p), nil
	}
	remain := len(p)
	if b.max > 0 && b.buf.Len()+remain > b.max {
		remain = b.max - b.buf.Len()
	}
	_, _ = b.buf.Write(p[:remain])
	return len(p), nil
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type Instance struct {
	corePath   string
	workDir    string
	ctrlAddr   string
	secret     string
	bwSlot     *Slot
	probeSlots []*Slot
	cmd        *exec.Cmd
	stderrBuf  *lockedBuffer
	httpClient *http.Client
	mu         sync.Mutex
	closed     bool
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func allocFreePorts(count int) ([]int, error) {
	listeners := make([]net.Listener, 0, count)
	ports := make([]int, 0, count)
	for i := 0; i < count; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			for _, l := range listeners {
				_ = l.Close()
			}
			return nil, err
		}
		listeners = append(listeners, ln)
		ports = append(ports, ln.Addr().(*net.TCPAddr).Port)
	}
	for _, l := range listeners {
		_ = l.Close()
	}
	return ports, nil
}

func BuildConfigYAML(ctrlPort int, secret string, bwPort int, probePorts []int, proxyDefs []map[string]any) ([]byte, error) {
	names := make([]string, 0, len(proxyDefs))
	seen := map[string]bool{}
	for _, p := range proxyDefs {
		name, _ := p["name"].(string)
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, errors.New("沙箱节点列表为空")
	}

	groups := make([]map[string]any, 0, 1+len(probePorts))
	listeners := make([]map[string]any, 0, 1+len(probePorts))

	groups = append(groups, map[string]any{
		"name":    BandwidthSlotName,
		"type":    "select",
		"proxies": names,
	})
	listeners = append(listeners, map[string]any{
		"name":   "st-bw",
		"type":   "socks",
		"port":   bwPort,
		"listen": "127.0.0.1",
		"proxy":  BandwidthSlotName,
	})

	for i, port := range probePorts {
		slotName := fmt.Sprintf("__ST_SLOT_%d__", i)
		groups = append(groups, map[string]any{
			"name":    slotName,
			"type":    "select",
			"proxies": names,
		})
		listeners = append(listeners, map[string]any{
			"name":   fmt.Sprintf("st-slot-%d", i),
			"type":   "socks",
			"port":   port,
			"listen": "127.0.0.1",
			"proxy":  slotName,
		})
	}

	doc := map[string]any{
		"mode":                "rule",
		"log-level":           "error",
		"allow-lan":           false,
		"ipv6":                false,
		"external-controller": fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		"secret":              secret,
		"dns": map[string]any{
			"enable":        true,
			"enhanced-mode": "redir-host",
			"default-nameserver": []string{
				"223.5.5.5",
				"119.29.29.29",
			},
			"nameserver": []string{
				"223.5.5.5",
				"119.29.29.29",
			},
			"proxy-server-nameserver": []string{
				"223.5.5.5",
				"119.29.29.29",
			},
		},
		"proxies":      proxyDefs,
		"proxy-groups": groups,
		"listeners":    listeners,
		"rules":        []string{"MATCH,DIRECT"},
	}

	return yaml.Marshal(doc)
}

func Start(ctx context.Context, corePath, runBaseDir string, proxyDefs []map[string]any, probeSlotCount int) (*Instance, error) {
	if probeSlotCount < 1 {
		probeSlotCount = 1
	}
	if probeSlotCount > 12 {
		probeSlotCount = 12
	}
	if _, err := os.Stat(corePath); err != nil {
		return nil, fmt.Errorf("未找到 clash_meta 核心文件 %s: %w", corePath, err)
	}
	if err := os.MkdirAll(runBaseDir, 0o755); err != nil {
		return nil, err
	}
	workDir := filepath.Join(runBaseDir, "run-"+randomHex(6))
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return nil, err
	}
	// 确保目录可被 nobody:nogroup 访问
	_ = os.Chmod(runBaseDir, 0o755)
	_ = os.Chmod(workDir, 0o755)

	ports, err := allocFreePorts(2 + probeSlotCount)
	if err != nil {
		_ = os.RemoveAll(workDir)
		return nil, err
	}
	ctrlPort := ports[0]
	bwPort := ports[1]
	probePorts := ports[2:]
	secret := randomHex(16)

	cfgYAML, err := BuildConfigYAML(ctrlPort, secret, bwPort, probePorts, proxyDefs)
	if err != nil {
		_ = os.RemoveAll(workDir)
		return nil, err
	}
	cfgPath := filepath.Join(workDir, "config.yaml")
	if err := os.WriteFile(cfgPath, cfgYAML, 0o600); err != nil {
		_ = os.RemoveAll(workDir)
		return nil, err
	}
	// 将临时工作目录与配置文件收紧为仅 nobody(65534) 与 root 可读
	_ = os.Chmod(workDir, 0o700)
	if os.Geteuid() == 0 {
		_ = os.Chown(workDir, 65534, 65534)
		_ = os.Chown(cfgPath, 65534, 65534)
	}

	cmd := exec.Command(corePath, "-d", workDir, "-f", cfgPath)
	configureSandboxProcess(cmd)
	stderr := &lockedBuffer{max: 16 * 1024}
	cmd.Stderr = stderr
	cmd.Stdout = stderr

	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(workDir)
		return nil, fmt.Errorf("启动沙箱 clash_meta 失败: %w", err)
	}

	inst := &Instance{
		corePath:   corePath,
		workDir:    workDir,
		ctrlAddr:   fmt.Sprintf("http://127.0.0.1:%d", ctrlPort),
		secret:     secret,
		bwSlot:     &Slot{Name: BandwidthSlotName, ProxyAddr: fmt.Sprintf("127.0.0.1:%d", bwPort)},
		probeSlots: make([]*Slot, 0, len(probePorts)),
		cmd:        cmd,
		stderrBuf:  stderr,
		httpClient: &http.Client{
			Timeout: 8 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        32,
				MaxIdleConnsPerHost: 32,
				IdleConnTimeout:     30 * time.Second,
			},
		},
	}
	for i, p := range probePorts {
		inst.probeSlots = append(inst.probeSlots, &Slot{
			Name:      fmt.Sprintf("__ST_SLOT_%d__", i),
			ProxyAddr: fmt.Sprintf("127.0.0.1:%d", p),
		})
	}

	// 等待沙箱控制器就绪（最多 6 秒）
	if err := inst.waitReady(ctx, 6*time.Second); err != nil {
		inst.Close()
		return nil, err
	}
	return inst, nil
}

func (s *Instance) waitReady(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	// 注意：Mihomo 会先启动 HTTP 控制端口（/version 立即返回 200），再异步完成 proxy-groups 挂载。
	// 因此必须等到 /proxies/__ST_BW__ 返回 200 才代表沙箱所有节点与策略槽位已完全就绪！
	readyURL := s.ctrlAddr + "/proxies/" + url.PathEscape(BandwidthSlotName)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, readyURL, nil)
		req.Header.Set("Authorization", "Bearer "+s.secret)
		resp, err := s.httpClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	msg := strings.TrimSpace(s.stderrBuf.String())
	if len(msg) > 400 {
		msg = msg[len(msg)-400:]
	}
	if msg != "" {
		return fmt.Errorf("沙箱 clash_meta 启动超时: %s", msg)
	}
	return errors.New("沙箱 clash_meta 启动超时")
}

func (s *Instance) BandwidthSlot() *Slot {
	return s.bwSlot
}

func (s *Instance) ProbeSlots() []*Slot {
	return s.probeSlots
}

func (s *Instance) SwitchSlot(ctx context.Context, slot *Slot, proxyName string) error {
	b, _ := json.Marshal(map[string]string{"name": proxyName})
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, s.ctrlAddr+"/proxies/"+url.PathEscape(slot.Name), bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("sandbox switch failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (s *Instance) TestDelay(ctx context.Context, proxyName, testURL string, timeoutMs int) (int, error) {
	if timeoutMs <= 0 {
		timeoutMs = 3500
	}
	q := url.Values{}
	q.Set("url", testURL)
	q.Set("timeout", fmt.Sprintf("%d", timeoutMs))
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs+1500)*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, fmt.Sprintf("%s/proxies/%s/delay?%s", s.ctrlAddr, url.PathEscape(proxyName), q.Encode()), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+s.secret)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, fmt.Errorf("delay http %d", resp.StatusCode)
	}
	var res struct {
		Delay int `json:"delay"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return 0, err
	}
	if res.Delay <= 0 {
		return 0, errors.New("timeout")
	}
	return res.Delay, nil
}

func (s *Instance) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()

	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func() {
			_ = s.cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
			_ = s.cmd.Process.Kill()
			<-done
		}
	}
	if s.workDir != "" {
		_ = os.RemoveAll(s.workDir)
	}
}
