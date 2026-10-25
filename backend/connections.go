package backend

import (
	"context"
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

type knownNetwork struct {
	cidr string
	name string
}

var knownNetworks = []knownNetwork{
	// VK / Mail.ru
	{"87.240.128.0/18", "ВКонтакте (vk.com, dev.vk.ru)"},
	{"87.240.192.0/19", "ВКонтакте (vk.com, dev.vk.ru)"},
	{"93.186.224.0/21", "ВКонтакте (vk.com)"},
	{"95.142.192.0/21", "ВКонтакте (vk.com)"},
	{"95.213.0.0/18", "ВКонтакте (vk.com, id.vk.com)"},
	{"95.163.0.0/16", "ВКонтакте / Mail.ru"},
	{"94.100.176.0/20", "Mail.ru / VK"},
	{"128.140.168.0/21", "Mail.ru / VK"},
	{"178.237.16.0/20", "Mail.ru / VK"},
	{"217.69.128.0/19", "Mail.ru / VK"},
	// Yandex
	{"5.45.192.0/18", "Яндекс (ya.ru, yandex.ru)"},
	{"5.255.192.0/18", "Яндекс (ya.ru, yandex.ru)"},
	{"77.88.0.0/18", "Яндекс (ya.ru, yandex.ru)"},
	{"87.250.224.0/19", "Яндекс (ya.ru, yandex.ru)"},
	{"93.158.128.0/18", "Яндекс (ya.ru, yandex.ru)"},
	{"178.154.128.0/18", "Яндекс (ya.ru, yandex.ru)"},
	{"213.180.192.0/19", "Яндекс (ya.ru, yandex.ru)"},
	// Gosuslugi / Government
	{"109.207.0.0/19", "Госуслуги (gosuslugi.ru)"},
	// CustomServer
	{"198.51.100.185/32", "Game Server Panel"},
	{"198.51.100.213/32", "Game Node 2"},
	{"203.0.113.232/32", "Game Node 1"},
	// Telegram
	{"149.154.160.0/20", "Telegram"},
	{"91.108.4.0/22", "Telegram"},
	{"91.108.8.0/22", "Telegram"},
	{"91.108.56.0/22", "Telegram"},
	// Steam / Valve
	{"162.254.192.0/21", "Steam / Valve"},
	{"155.133.224.0/19", "Steam / Valve"},
	{"208.64.200.0/21", "Steam / Valve"},
	// Discord / Cloudflare
	{"162.158.0.0/15", "Discord / Cloudflare"},
	{"104.16.0.0/12", "Cloudflare"},
	{"172.64.0.0/13", "Cloudflare"},
	// Google / YouTube
	{"142.250.0.0/15", "Google / YouTube"},
	{"172.217.0.0/16", "Google / YouTube"},
	{"216.58.192.0/19", "Google / YouTube"},
	{"74.125.0.0/16", "Google / YouTube"},
	{"173.194.0.0/16", "Google / YouTube"},
	{"209.85.128.0/17", "Google / YouTube"},
	{"108.177.0.0/17", "Google / YouTube"},
	{"37.18.0.0/16", "Google Video CDN / YouTube"},
	{"8.6.112.0/24", "Google"},
}

var (
	dnsCacheMu     sync.RWMutex
	dnsCache       = make(map[string]string)
	lastDNSPoll    time.Time
	pendingLookups sync.Map
)

// PopulateDNSCache добавляет соответствия IP -> Domain в кэш.
func PopulateDNSCache(mappings map[string]string) {
	if len(mappings) == 0 {
		return
	}
	dnsCacheMu.Lock()
	for ip, host := range mappings {
		if ip != "" && host != "" {
			dnsCache[ip] = host
		}
	}
	dnsCacheMu.Unlock()
}

// IdentifyKnownHost определяет имя известного сервиса или домен по IP-адресу.
func IdentifyKnownHost(remoteIPStr string) string {
	ipStr := remoteIPStr
	if idx := strings.LastIndex(remoteIPStr, ":"); idx != -1 {
		ipStr = remoteIPStr[:idx]
	}
	ipStr = strings.Trim(ipStr, "[]")
	ip := net.ParseIP(ipStr)
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsPrivate() {
		return ""
	}

	// 1. Проверяем кэш DNS (полученный через локальный DNS-клиент Windows)
	dnsCacheMu.RLock()
	cachedHost, found := dnsCache[ipStr]
	dnsCacheMu.RUnlock()
	if found && cachedHost != "" {
		return cachedHost
	}

	// 2. Проверяем известные подсети (VK, Yandex, Google, Telegram, Steam, Cloudflare)
	for _, kn := range knownNetworks {
		_, ipNet, err := net.ParseCIDR(kn.cidr)
		if err == nil && ipNet.Contains(ip) {
			return kn.name
		}
	}

	// 3. Запускаем асинхронный обратный DNS-запрос (PTR) для неизвестных IP
	if _, loading := pendingLookups.LoadOrStore(ipStr, true); !loading {
		go func(targetIP string) {
			defer pendingLookups.Delete(targetIP)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			var r net.Resolver
			names, err := r.LookupAddr(ctx, targetIP)
			if err == nil && len(names) > 0 {
				host := strings.TrimSuffix(names[0], ".")
				dnsCacheMu.Lock()
				dnsCache[targetIP] = host
				dnsCacheMu.Unlock()
			}
		}(ipStr)
	}

	return ""
}
