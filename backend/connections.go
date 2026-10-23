package backend

import (
	"net"
	"strings"
	"sync"
	"time"
)

// ConnectionInfo — информация об активном сетевом соединении системы.
type ConnectionInfo struct {
	PID         uint32 `json:"pid"`
	Process     string `json:"process"`
	Protocol    string `json:"protocol"`   // "TCP" или "UDP"
	LocalAddr   string `json:"localAddr"`
	RemoteAddr  string `json:"remoteAddr"`
	RemoteHost  string `json:"remoteHost,omitempty"`
	State       string `json:"state"`       // "ESTABLISHED", "LISTEN", "TIME_WAIT" и т.д.
	Route       string `json:"route"`       // "tunnel", "direct", "local"
	RouteReason string `json:"routeReason"` // описание маршрута
}

// TrafficStats — статистика скорости и объёма сетевого трафика.
type TrafficStats struct {
	DownloadSpeed uint64 `json:"downloadSpeed"` // байт/сек
	UploadSpeed   uint64 `json:"uploadSpeed"`   // байт/сек
	TotalRx       uint64 `json:"totalRx"`       // всего байт получено
	TotalTx       uint64 `json:"totalTx"`       // всего байт отправлено
	TunnelActive  bool   `json:"tunnelActive"`  // активен ли туннель VPN
	TotalConns    int    `json:"totalConns"`
	TunnelConns   int    `json:"tunnelConns"`
	DirectConns   int    `json:"directConns"`
	LocalConns    int    `json:"localConns"`
}

// ConnectionsSnapshot — единый снимок состояния соединений и скорости.
type ConnectionsSnapshot struct {
	Stats       TrafficStats     `json:"stats"`
	Connections []ConnectionInfo `json:"connections"`
}

// TrafficTracker рассчитывает скорость передачи данных по дельте байт.
type TrafficTracker struct {
	mu        sync.Mutex
	lastRx    uint64
	lastTx    uint64
	lastTime  time.Time
	downSpeed uint64
	upSpeed   uint64
	totalRx   uint64
	totalTx   uint64
}

var globalTrafficTracker = &TrafficTracker{}

// UpdateTraffic обновляет счётчики и возвращает текущую скорость и общий трафик.
func (t *TrafficTracker) UpdateTraffic(currentRx, currentTx uint64) (downSpeed, upSpeed, totalRx, totalTx uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	if t.lastTime.IsZero() {
		t.lastRx = currentRx
		t.lastTx = currentTx
		t.lastTime = now
		t.totalRx = currentRx
		t.totalTx = currentTx
		return 0, 0, currentRx, currentTx
	}

	deltaSec := now.Sub(t.lastTime).Seconds()
	if deltaSec >= 0.3 {
		if currentRx >= t.lastRx {
			t.downSpeed = uint64(float64(currentRx-t.lastRx) / deltaSec)
		} else {
			// Перезапуск интерфейса или переполнение
			t.downSpeed = 0
		}

		if currentTx >= t.lastTx {
			t.upSpeed = uint64(float64(currentTx-t.lastTx) / deltaSec)
		} else {
			t.upSpeed = 0
		}

		t.lastRx = currentRx
		t.lastTx = currentTx
		t.lastTime = now
	}

	t.totalRx = currentRx
	t.totalTx = currentTx
	return t.downSpeed, t.upSpeed, t.totalRx, t.totalTx
}

// DetermineRoute определяет, через какой интерфейс направляется трафик к remoteIPStr.
func DetermineRoute(remoteIPStr string, excludeCIDRs []string, tunnelActive bool) (route string, reason string) {
	ipStr := remoteIPStr
	if idx := strings.LastIndex(remoteIPStr, ":"); idx != -1 {
		ipStr = remoteIPStr[:idx]
	}
	ipStr = strings.Trim(ipStr, "[]")

	ip := net.ParseIP(ipStr)
	if ip == nil || ip.IsUnspecified() {
		return "local", "Служебный"
	}
	if ip.IsLoopback() {
		return "local", "Локально (Loopback)"
	}
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return "direct", "Локальная сеть (LAN)"
	}

	// Проверка на совпадение с исключениями (прямой трафик мимо VPN)
	for _, cidr := range excludeCIDRs {
		cidr = strings.TrimSpace(cidr)
		if cidr == "" {
			continue
		}
		if !strings.Contains(cidr, "/") {
			if strings.Contains(cidr, ":") {
				cidr += "/128"
			} else {
				cidr += "/32"
			}
		}
		_, ipNet, err := net.ParseCIDR(cidr)
		if err == nil && ipNet.Contains(ip) {
			return "direct", "Исключение (БС / Провайдер)"
		}
	}

	if tunnelActive {
		return "tunnel", "Туннель (VPN)"
	}
	return "direct", "Напрямую (Туннель выключен)"
}
