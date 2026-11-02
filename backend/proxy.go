package backend

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/tun/netstack"
)

// ProxyServer — легковесный локальный SOCKS5 & HTTP CONNECT прокси сервер,
// поддерживающий раздельное туннелирование (Split Tunneling) по доменам и правилам.
type ProxyServer struct {
	listener       net.Listener
	tnet           *netstack.Net
	logf           wgLogFunc
	ctx            context.Context
	cancel         context.CancelFunc
	wg             sync.WaitGroup
	rulesMu        sync.RWMutex
	routingMode    string
	directDomains  []string
	directRuSuffix bool
}

func startProxyServer(tnet *netstack.Net, opts WGOptions, logf wgLogFunc) (*ProxyServer, error) {
	port := opts.ProxyPort
	if port <= 0 || port > 65535 {
		port = 10808
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, fmt.Errorf("proxy listen: %w", err)
		}
	}

	mode := opts.RoutingMode
	if mode == "" {
		mode = "rule"
	}

	ctx, cancel := context.WithCancel(context.Background())
	ps := &ProxyServer{
		listener:       ln,
		tnet:           tnet,
		logf:           logf,
		ctx:            ctx,
		cancel:         cancel,
		routingMode:    mode,
		directDomains:  opts.DirectDomains,
		directRuSuffix: opts.DirectRuSuffix,
	}

	ps.wg.Add(1)
	go ps.serve()
	return ps, nil
}

func (ps *ProxyServer) Addr() string {
	if ps.listener != nil {
		return ps.listener.Addr().String()
	}
	return ""
}

func (ps *ProxyServer) Close() error {
	ps.cancel()
	if ps.listener != nil {
		_ = ps.listener.Close()
	}
	ps.wg.Wait()
	return nil
}

func (ps *ProxyServer) UpdateRules(opts WGOptions) {
	ps.rulesMu.Lock()
	defer ps.rulesMu.Unlock()
	mode := opts.RoutingMode
	if mode == "" {
		mode = "rule"
	}
	ps.routingMode = mode
	ps.directDomains = opts.DirectDomains
	ps.directRuSuffix = opts.DirectRuSuffix
}

func (ps *ProxyServer) shouldBypass(host string) bool {
	ps.rulesMu.RLock()
	defer ps.rulesMu.RUnlock()

	if ps.routingMode == "global" {
		return false
	}
	host = strings.ToLower(strings.TrimSpace(host))
	// Если включён обход суффиксов .ru, .рф, .su
	if ps.directRuSuffix {
		if strings.HasSuffix(host, ".ru") || strings.HasSuffix(host, ".xn--p1ai") || strings.HasSuffix(host, ".su") {
			return true
		}
	}
	for _, rule := range ps.directDomains {
		r := strings.ToLower(strings.TrimSpace(rule))
		if r == "" {
			continue
		}
		if host == r {
			return true
		}
		if strings.HasPrefix(r, "*.") {
			suffix := r[1:] // .domain.com
			if strings.HasSuffix(host, suffix) || host == r[2:] {
				return true
			}
		}
	}
	return false
}

func (ps *ProxyServer) dialTarget(target, host string) (net.Conn, error) {
	if ps.shouldBypass(host) {
		// Прямое соединение через провайдера без VPN
		d := net.Dialer{Timeout: 10 * time.Second}
		return d.DialContext(ps.ctx, "tcp", target)
	}

	// Соединение через WireGuard туннель
	dialCtx, cancel := context.WithTimeout(ps.ctx, 15*time.Second)
	defer cancel()
	return ps.tnet.DialContext(dialCtx, "tcp", target)
}

func (ps *ProxyServer) serve() {
	defer ps.wg.Done()
	for {
		conn, err := ps.listener.Accept()
		if err != nil {
			if ps.ctx.Err() != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		go ps.handleConn(conn)
	}
}

func (ps *ProxyServer) handleConn(client net.Conn) {
	defer client.Close()

	reader := bufio.NewReader(client)
	firstByte, err := reader.Peek(1)
	if err != nil {
		return
	}

	if firstByte[0] == 0x05 {
		ps.handleSocks5(client, reader)
	} else {
		ps.handleHTTP(client, reader)
	}
}

// SOCKS5 (RFC 1928)
func (ps *ProxyServer) handleSocks5(client net.Conn, r *bufio.Reader) {
	// 1. Handshake
	ver, err := r.ReadByte()
	if err != nil || ver != 0x05 {
		return
	}
	nmethods, err := r.ReadByte()
	if err != nil || nmethods == 0 {
		return
	}
	methods := make([]byte, nmethods)
	if _, err := io.ReadFull(r, methods); err != nil {
		return
	}

	if _, err := client.Write([]byte{0x05, 0x00}); err != nil {
		return
	}

	// 2. Request
	header := make([]byte, 4)
	if _, err := io.ReadFull(r, header); err != nil {
		return
	}
	if header[0] != 0x05 || header[1] != 0x01 { // CMD != CONNECT
		_, _ = client.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	var host string
	switch header[3] {
	case 0x01: // IPv4
		ip := make([]byte, 4)
		if _, err := io.ReadFull(r, ip); err != nil {
			return
		}
		host = net.IP(ip).String()
	case 0x03: // Domain name
		lenByte, err := r.ReadByte()
		if err != nil {
			return
		}
		domain := make([]byte, lenByte)
		if _, err := io.ReadFull(r, domain); err != nil {
			return
		}
		host = string(domain)
	case 0x04: // IPv6
		ip := make([]byte, 16)
		if _, err := io.ReadFull(r, ip); err != nil {
			return
		}
		host = net.IP(ip).String()
	default:
		_, _ = client.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	var portBytes [2]byte
	if _, err := io.ReadFull(r, portBytes[:]); err != nil {
		return
	}
	port := binary.BigEndian.Uint16(portBytes[:])
	target := net.JoinHostPort(host, strconv.Itoa(int(port)))

	targetConn, err := ps.dialTarget(target, host)
	if err != nil {
		_, _ = client.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer targetConn.Close()

	if _, err := client.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}); err != nil {
		return
	}

	relay(client, targetConn)
}

// HTTP CONNECT Proxy
func (ps *ProxyServer) handleHTTP(client net.Conn, r *bufio.Reader) {
	reqLine, err := r.ReadString('\n')
	if err != nil {
		return
	}
	parts := strings.Fields(reqLine)
	if len(parts) < 2 {
		return
	}
	method, target := parts[0], parts[1]

	for {
		line, err := r.ReadString('\n')
		if err != nil || line == "\r\n" || line == "\n" {
			break
		}
	}

	if strings.ToUpper(method) != "CONNECT" {
		_, _ = client.Write([]byte("HTTP/1.1 501 Not Implemented\r\n\r\n"))
		return
	}

	host, _, err := net.SplitHostPort(target)
	if err != nil {
		host = target
	}

	targetConn, err := ps.dialTarget(target, host)
	if err != nil {
		_, _ = client.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
		return
	}
	defer targetConn.Close()

	if _, err := client.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		return
	}

	relay(client, targetConn)
}

func relay(c1, c2 net.Conn) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(c2, c1)
		if tc, ok := c2.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(c1, c2)
		if tc, ok := c1.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	wg.Wait()
}
