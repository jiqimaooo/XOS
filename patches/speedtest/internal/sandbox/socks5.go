package sandbox

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"
)

// DialSOCKS5 建立标准 RFC1928 SOCKS5 代理连接，强制使用域名模式（ATYP=0x03）将 DNS 解析交给远端代理节点
func DialSOCKS5(ctx context.Context, proxyAddr, targetAddr string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		return nil, err
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum < 1 || portNum > 65535 {
		return nil, fmt.Errorf("invalid target port: %s", portStr)
	}
	if len(host) == 0 || len(host) > 255 {
		return nil, fmt.Errorf("invalid target host length: %d", len(host))
	}

	dialer := &net.Dialer{Timeout: 8 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, err
	}

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	}

	// 1. Greeting: VER=5, NMETHODS=1, NO AUTH=0
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		conn.Close()
		return nil, err
	}
	var greet [2]byte
	if _, err := io.ReadFull(conn, greet[:]); err != nil {
		conn.Close()
		return nil, err
	}
	if greet[0] != 0x05 || greet[1] != 0x00 {
		conn.Close()
		return nil, fmt.Errorf("socks5 auth rejected: %x %x", greet[0], greet[1])
	}

	// 2. Connect request: VER=5, CMD=1(CONNECT), RSV=0, ATYP=3(DOMAINNAME)
	req := make([]byte, 0, 7+len(host))
	req = append(req, 0x05, 0x01, 0x00, 0x03, byte(len(host)))
	req = append(req, host...)
	var pbuf [2]byte
	binary.BigEndian.PutUint16(pbuf[:], uint16(portNum))
	req = append(req, pbuf[:]...)
	if _, err := conn.Write(req); err != nil {
		conn.Close()
		return nil, err
	}

	// 3. Reply header: VER, REP, RSV, ATYP
	var rep [4]byte
	if _, err := io.ReadFull(conn, rep[:]); err != nil {
		conn.Close()
		return nil, err
	}
	if rep[0] != 0x05 {
		conn.Close()
		return nil, errors.New("invalid socks5 reply version")
	}
	if rep[1] != 0x00 {
		conn.Close()
		return nil, fmt.Errorf("socks5 connect failed code=0x%02x", rep[1])
	}

	// Drain BND.ADDR + BND.PORT
	var drainLen int
	switch rep[3] {
	case 0x01:
		drainLen = 4 + 2
	case 0x04:
		drainLen = 16 + 2
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(conn, l[:]); err != nil {
			conn.Close()
			return nil, err
		}
		drainLen = int(l[0]) + 2
	default:
		conn.Close()
		return nil, fmt.Errorf("unknown socks5 atyp: 0x%02x", rep[3])
	}
	if drainLen > 0 {
		buf := make([]byte, drainLen)
		if _, err := io.ReadFull(conn, buf); err != nil {
			conn.Close()
			return nil, err
		}
	}

	// 清除握手阶段的临时 deadline，交由上层 HTTP client 控制
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}
