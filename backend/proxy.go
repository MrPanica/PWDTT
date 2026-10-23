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
// перенаправляющий соединения через WireGuard Netstack без создания TUN интерфейса.
type ProxyServer struct {
	listener net.Listener
	tnet     *netstack.Net
	logf     wgLogFunc
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

func startProxyServer(tnet *netstack.Net, port int, logf wgLogFunc) (*ProxyServer, error) {
	if port <= 0 || port > 65535 {
		port = 10808
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Fallback на свободный порт если дефолтный занят
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, fmt.Errorf("proxy listen: %w", err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	ps := &ProxyServer{
		listener: ln,
		tnet:     tnet,
		logf:     logf,
		ctx:      ctx,
		cancel:   cancel,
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
	// 1. Handshake: VER (1), NMETHODS (1), METHODS (N)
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

	// Отвечаем 0x05 (SOCKS5), 0x00 (NO AUTH)
	if _, err := client.Write([]byte{0x05, 0x00}); err != nil {
		return
	}

	// 2. Request: VER (1), CMD (1), RSV (1), ATYP (1), DST.ADDR, DST.PORT (2)
	header := make([]byte, 4)
	if _, err := io.ReadFull(r, header); err != nil {
		return
	}
	if header[0] != 0x05 || header[1] != 0x01 { // CMD != CONNECT
		_, _ = client.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0}) // Command not supported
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
		_, _ = client.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0}) // Address type not supported
		return
	}

	var portBytes [2]byte
	if _, err := io.ReadFull(r, portBytes[:]); err != nil {
		return
	}
	port := binary.BigEndian.Uint16(portBytes[:])
	target := net.JoinHostPort(host, strconv.Itoa(int(port)))

	// Dialing through WireGuard Netstack
	dialCtx, cancel := context.WithTimeout(ps.ctx, 15*time.Second)
	defer cancel()

	targetConn, err := ps.tnet.DialContext(dialCtx, "tcp", target)
	if err != nil {
		_, _ = client.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0}) // Connection refused
		return
	}
	defer targetConn.Close()

	// Reply Success: 0x05, 0x00, 0x00, 0x01 (IPv4 0.0.0.0:0)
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

	// Читаем заголовки до пустой строки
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

	dialCtx, cancel := context.WithTimeout(ps.ctx, 15*time.Second)
	defer cancel()

	targetConn, err := ps.tnet.DialContext(dialCtx, "tcp", target)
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
