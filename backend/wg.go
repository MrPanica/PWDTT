package backend

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// WG — управление WireGuard интерфейсом.
var wg = &WG{}

const wgIface = "pwdtt-wg"

// Статический GUID для Wintun задан в wg_windows_init.go (windows-only),
// чтобы не плодить адаптеры (pwdtt-wg 2, pwdtt-wg 3) при крашах приложения.

// ═══════════════════════════════════════════════════
// PUBLIC API
// ═══════════════════════════════════════════════════

type WG struct {
	activeRoutes   []string
	activeRoutesMu sync.Mutex

	// stateMu сериализует Apply/Teardown и защищает поля ниже:
	// Apply вызывается из горутины forwardEvents, Teardown — из потока
	// Wails-биндинга (Disconnect), одновременный доступ = гонка.
	stateMu sync.Mutex

	// Windows/macOS userspace-specific
	activeDevice        *device.Device
	activeTun           tun.Device
	activeExcludeRoutes []string
	lastTurnIPs         []string
	physGW              string // physical gateway saved during apply for restore on teardown
	physMetric          string // physical gateway metric saved during apply
	activeProxy         *ProxyServer

	// macOS-specific: соединение с привилегированным helper-процессом
	helperConn *net.UnixConn
}

type WGOptions struct {
	CustomExcludes []string
	DNSServers     []string
	BlockIPv6      bool
	TunnelMode     string
	ProxyPort      int
	BypassRuSites  bool
	RoutingMode    string
	DirectDomains  []string
	DirectRuSuffix bool
}

type wgLogFunc func(msg string)

func (w *WG) Apply(conf string, turnIPs []string, opts WGOptions, logf wgLogFunc) error {
	if logf == nil {
		logf = func(msg string) { log.Printf("[WG] %s", msg) }
	}
	switch runtime.GOOS {
	case "linux":
		return w.applyLinux(conf, turnIPs, opts, logf)
	case "windows":
		return w.applyWindows(conf, turnIPs, opts, logf)
	case "darwin":
		return w.applyDarwin(conf, turnIPs, logf)
	default:
		return fmt.Errorf("unsupported platform: %s", runtime.GOOS)
	}
}

// CleanupStaleExcludeRoutes убирает exclude-маршруты, оставшиеся после краша
// прошлого запуска (когда helper не успел сделать уборку). Вызывать при
// старте приложения; на платформах без такой проблемы — no-op.
func CleanupStaleExcludeRoutes(logf wgLogFunc) {
	if logf == nil {
		logf = func(msg string) { log.Printf("[WG] %s", msg) }
	}
	if runtime.GOOS == "darwin" {
		cleanupStaleExcludeRoutesDarwin(logf)
	}
	if runtime.GOOS == "windows" {
		cleanupStaleExcludeRoutesWindows(logf, nil)
	}
}

func (w *WG) Teardown() {
	switch runtime.GOOS {
	case "linux":
		w.teardownLinux()
	case "windows":
		w.teardownWindows()
	case "darwin":
		w.teardownDarwin()
	}
}

func (w *WG) GetActiveExcludeCIDRs() []string {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()
	res := make([]string, len(w.activeExcludeRoutes))
	copy(res, w.activeExcludeRoutes)
	return res
}

func (w *WG) IsTunnelActive() bool {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()
	return w.activeDevice != nil || w.activeTun != nil || w.activeProxy != nil
}

func GetActiveExcludeCIDRs() []string {
	return wg.GetActiveExcludeCIDRs()
}

func IsTunnelActive() bool {
	return wg.IsTunnelActive()
}

// AddExcludeRoutes динамически добавляет прямые маршруты (/32) для обнаруженных TURN IP через физический шлюз.
func (w *WG) AddExcludeRoutes(turnIPs []string) {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()

	if w.physGW == "" || len(turnIPs) == 0 {
		return
	}

	for _, raw := range turnIPs {
		ip := strings.TrimSpace(raw)
		if ip == "" {
			continue
		}
		cidr := ip + "/32"
		already := false
		for _, ex := range w.activeExcludeRoutes {
			if ex == cidr || ex == ip {
				already = true
				break
			}
		}
		if !already {
			w.activeExcludeRoutes = append(w.activeExcludeRoutes, cidr)
			w.lastTurnIPs = append(w.lastTurnIPs, ip)
			if runtime.GOOS == "windows" {
				_ = runCmdWindows("route", "add", ip, "mask", "255.255.255.255", w.physGW)
			}
		}
	}
}

func AddExcludeRoutes(turnIPs []string) {
	wg.AddExcludeRoutes(turnIPs)
}

// ═══════════════════════════════════════════════════
// COMMON — парсинг конфига
// ═══════════════════════════════════════════════════

var wgQuickOnlyFields = map[string]bool{
	"address": true, "dns": true, "mtu": true,
	"preup": true, "postup": true, "predown": true, "postdown": true,
	"saveconfig": true,
}

var vkExcludeCIDRs = []string{
	"87.240.128.0/18", "87.240.192.0/19", "90.156.0.0/16",
	"93.186.224.0/21", "95.142.192.0/21", "95.163.0.0/16",
	"95.213.0.0/18", "155.212.192.0/20", "185.16.28.0/22",
	"194.67.64.0/18", "195.82.146.0/23", "213.180.193.0/24",
	"91.231.128.0/19", "193.203.40.0/22",
}

// ruWhitelistCIDRs — диапазоны ключевых сервисов РФ / Белого списка
// для прямого выхода через шлюз провайдера по чистому IP.
var ruWhitelistCIDRs = []string{
	// Yandex
	"5.45.192.0/18", "5.255.192.0/18", "77.88.0.0/18", "87.250.224.0/19",
	"93.158.128.0/18", "178.154.128.0/18", "213.180.192.0/19",
	// Mail.ru / VK / OK
	"94.100.176.0/20", "128.140.168.0/21", "178.237.16.0/20", "217.69.128.0/19",
	// Gosuslugi / Rostelecom / Government
	"109.207.0.0/19", "213.59.0.0/17", "188.254.0.0/17", "81.177.0.0/17", "95.173.128.0/18",
	// Banks & Finance (Sber, Tinkoff, Alfa, VTB, NSPK/Mir)
	"194.54.14.0/24", "194.54.64.0/19", "91.194.226.0/23", "91.194.228.0/22", "193.107.244.0/22",
	"84.252.144.0/20",
	// Major RU Infrastructure & Retail (Ozon, Wildberries, Avito, RuTube)
	"185.73.192.0/22", "46.226.122.0/24", "91.212.64.0/24", "91.223.93.0/24", "195.34.20.0/23", "37.16.107.0/24",
	"185.89.12.0/22", "185.89.14.0/23", "195.208.0.0/17", "185.165.120.0/22", "176.114.120.0/21",
}

func parseWGConfig(conf string) (addr, mtu string, allowedIPs []string, wgConf string) {
	var out strings.Builder
	scanner := bufio.NewScanner(strings.NewReader(conf))
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) == 2 {
			key := strings.ToLower(strings.TrimSpace(parts[0]))
			val := strings.TrimSpace(parts[1])
			switch key {
			case "address":
				addr = val
				continue
			case "mtu":
				mtu = val
				continue
			case "allowedips":
				for _, cidr := range strings.Split(val, ",") {
					if c := strings.TrimSpace(cidr); c != "" {
						allowedIPs = append(allowedIPs, c)
					}
				}
			default:
				if wgQuickOnlyFields[key] {
					continue
				}
			}
		}
		out.WriteString(line + "\n")
	}
	wgConf = out.String()
	return
}

// ═══════════════════════════════════════════════════
// LINUX — ip/wg команды через sudo
// ═══════════════════════════════════════════════════

func (w *WG) applyLinux(conf string, turnIPs []string, opts WGOptions, logf wgLogFunc) error {
	w.teardownLinux()

	addr, mtu, allowedIPs, wgConf := parseWGConfig(conf)
	if addr == "" {
		return fmt.Errorf("Address not found in wg config")
	}

	tmp, err := os.CreateTemp("", "wg-turn-*.conf")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.WriteString(wgConf); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	os.Chmod(tmpName, 0o644)

	if err := runCmdLinux("ip", "link", "add", wgIface, "type", "wireguard"); err != nil {
		return fmt.Errorf("ip link add: %w", err)
	}
	if err := runCmdLinux("wg", "setconf", wgIface, tmpName); err != nil {
		return fmt.Errorf("wg setconf: %w", err)
	}
	_ = runCmdLinux("ip", "addr", "flush", "dev", wgIface)
	if err := runCmdLinux("ip", "addr", "add", addr, "dev", wgIface); err != nil {
		return fmt.Errorf("ip addr add: %w", err)
	}
	if mtu != "" {
		_ = runCmdLinux("ip", "link", "set", wgIface, "mtu", mtu)
	}
	if err := runCmdLinux("ip", "link", "set", wgIface, "up"); err != nil {
		return fmt.Errorf("ip link set up: %w", err)
	}

	var routes []string
	gw := defaultGatewayLinux()
	if gw != "" {
		for _, ip := range turnIPs {
			if runCmdLinux("ip", "route", "add", ip+"/32", "via", gw) == nil {
				routes = append(routes, ip+"/32")
			}
		}
		for _, cidr := range vkExcludeCIDRs {
			if runCmdLinux("ip", "route", "add", cidr, "via", gw) == nil {
				routes = append(routes, cidr)
			}
		}
		for _, cidr := range opts.CustomExcludes {
			if c := strings.TrimSpace(cidr); c != "" {
				if runCmdLinux("ip", "route", "add", c, "via", gw) == nil {
					routes = append(routes, c)
				}
			}
		}
		for _, dns := range localDNSServers() {
			if runCmdLinux("ip", "route", "add", dns+"/32", "via", gw) == nil {
				routes = append(routes, dns+"/32")
			}
		}
	}
	for _, cidr := range allowedIPs {
		if runCmdLinux("ip", "route", "add", cidr, "dev", wgIface) == nil {
			routes = append(routes, "dev:"+cidr)
		}
	}

	w.activeRoutesMu.Lock()
	w.activeRoutes = routes
	w.activeRoutesMu.Unlock()
	return nil
}

func (w *WG) teardownLinux() {
	w.activeRoutesMu.Lock()
	routes := w.activeRoutes
	w.activeRoutes = nil
	w.activeRoutesMu.Unlock()

	for _, entry := range routes {
		if strings.HasPrefix(entry, "dev:") {
			_ = runCmdLinux("ip", "route", "del", strings.TrimPrefix(entry, "dev:"), "dev", wgIface)
		} else {
			_ = runCmdLinux("ip", "route", "del", entry)
		}
	}
	_ = runCmdLinux("ip", "link", "del", wgIface)
}

func runCmdLinux(name string, args ...string) error {
	cmd := exec.Command("sudo", append([]string{"-n", name}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %v: %w — %s", name, args, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func defaultGatewayLinux() string {
	cmd := exec.Command("ip", "route", "show", "default")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(out))
	for i, f := range fields {
		if f == "via" && i+1 < len(fields) {
			return fields[i+1]
		}
	}
	return ""
}

func localDNSServers() []string {
	data, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return nil
	}
	var result []string
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != "nameserver" {
			continue
		}
		ip := net.ParseIP(fields[1])
		if ip == nil || ip.IsLoopback() {
			continue
		}
		result = append(result, fields[1])
	}
	return result
}

// ═══════════════════════════════════════════════════
// WINDOWS — wintun + netsh + route
// ═══════════════════════════════════════════════════

var wintunDLLData []byte

// InitWintun устанавливает wintun.dll (вызывается из main_windows.go).
func InitWintun(dll []byte) { wintunDLLData = dll }

func (w *WG) applyWindows(conf string, turnIPs []string, opts WGOptions, logf wgLogFunc) error {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()
	w.teardownWindowsLocked()

	if opts.TunnelMode == "proxy" {
		return w.applyProxyLocked(conf, opts, logf)
	}

	if err := extractWintun(); err != nil {
		return fmt.Errorf("extract wintun.dll: %w", err)
	}

	addr, mtuStr, allowedIPs, wgConf := parseWGConfig(conf)
	if addr == "" {
		return fmt.Errorf("Address not found in wg config")
	}

	mtu := 1280
	if mtuStr != "" {
		fmt.Sscanf(mtuStr, "%d", &mtu)
	}
	if mtu < 576 {
		mtu = 1280
	} else if mtu > 1500 {
		mtu = 1500
	}

	// Определяем физический шлюз ДО создания Wintun-адаптера и перенастройки netsh.
	// Без физического шлюза нельзя добавлять 0.0.0.0/1 и 128.0.0.0/1 — иначе возникает петля маршрутизации.
	gw, metric := waitDefaultGatewayWindows(4 * time.Second)
	if gw == "" {
		return fmt.Errorf("физический шлюз не найден — отмена поднятия туннеля во избежание петли маршрутизации")
	}

	// Create wintun TUN interface
	logf(fmt.Sprintf("Создание TUN интерфейса %q (mtu=%d)", wgIface, mtu))
	tunDev, err := tun.CreateTUN(wgIface, mtu)
	if err != nil && shouldAttemptWintunRepair(err) {
		logf(fmt.Sprintf("Ошибка создания TUN (%v) — запускаем автовосстановление Wintun...", err))
		if repairErr := repairWintunDriver(logf); repairErr != nil {
			logf(fmt.Sprintf("Автовосстановление Wintun пропущено: %v", repairErr))
		} else {
			logf(fmt.Sprintf("Повторное создание TUN интерфейса %q (mtu=%d)", wgIface, mtu))
			tunDev, err = tun.CreateTUN(wgIface, mtu)
		}
	}
	if err != nil {
		return fmt.Errorf("create TUN: %w", err)
	}
	w.activeTun = tunDev

	// Create userspace WireGuard device
	logger := &device.Logger{
		Verbosef: func(format string, args ...interface{}) {},
		Errorf:   func(format string, args ...interface{}) { logf(fmt.Sprintf(format, args...)) },
	}
	dev := device.NewDevice(tunDev, conn.NewDefaultBind(), logger)
	w.activeDevice = dev

	uapi := uapiConf(wgConf)
	logf("Применение WireGuard конфига (uapi)")
	if err := dev.IpcSetOperation(strings.NewReader(uapi)); err != nil {
		w.teardownWindowsLocked()
		return fmt.Errorf("IpcSet: %w", err)
	}

	if err := dev.Up(); err != nil {
		w.teardownWindowsLocked()
		return fmt.Errorf("device up: %w", err)
	}
	logf("WireGuard устройство поднято")

	// Set IP address on the interface
	if err := runCmdWindows("netsh", "interface", "ip", "set", "address",
		"name="+wgIface, "source=static", addr, "none"); err != nil {
		host, mask, _ := parseCIDR(addr)
		if host != "" {
			_ = runCmdWindows("netsh", "interface", "ip", "set", "address",
				"name="+wgIface, "source=static", host, mask)
		}
	}

	// Set low metric on WG interface so it wins over physical default route
	_ = runCmdWindows("netsh", "interface", "ip", "set", "interface",
		"interface="+wgIface, "metric=1")

	// Set IPv4 subinterface MTU in Windows TCP/IP stack (critical fix for TLS / large packets)
	_ = runCmdWindows("netsh", "interface", "ipv4", "set", "subinterface",
		"interface="+wgIface, fmt.Sprintf("mtu=%d", mtu), "store=active")

	// Set primary and secondary DNS servers directly on the tunnel interface
	dnsPrimary := "1.1.1.1"
	dnsSecondary := "8.8.8.8"
	if len(opts.DNSServers) > 0 && strings.TrimSpace(opts.DNSServers[0]) != "" {
		dnsPrimary = strings.TrimSpace(opts.DNSServers[0])
		if len(opts.DNSServers) > 1 && strings.TrimSpace(opts.DNSServers[1]) != "" {
			dnsSecondary = strings.TrimSpace(opts.DNSServers[1])
		} else {
			dnsSecondary = ""
		}
	}
	_ = runCmdWindows("netsh", "interface", "ip", "set", "dns",
		"name="+wgIface, "source=static", dnsPrimary, "primary")
	if dnsSecondary != "" && dnsSecondary != dnsPrimary {
		_ = runCmdWindows("netsh", "interface", "ip", "add", "dns",
			"name="+wgIface, dnsSecondary, "index=2")
	}

	// Block IPv6 leaks if requested (store=active чтобы не оставлять persistent-маршруты в реестре)
	if opts.BlockIPv6 {
		_ = runCmdWindows("netsh", "interface", "ipv6", "set", "interface", "interface="+wgIface, "metric=1")
		_ = runCmdWindows("netsh", "interface", "ipv6", "add", "route", "::/0", wgIface, "metric=1", "store=active")
	}

	// Перепроверяем физический шлюз после netsh-настройки перед добавлением маршрутов туннеля
	if gwNow, metricNow := waitDefaultGatewayWindows(2 * time.Second); gwNow != "" {
		gw, metric = gwNow, metricNow
	} else {
		w.teardownWindowsLocked()
		return fmt.Errorf("физический шлюз потерян во время настройки туннеля, откат")
	}
	logf(fmt.Sprintf("Default gateway: %s (metric %s)", gw, metric))
	w.physGW = gw
	// Если метрика завышена (от старых запусков или сбоев), сбрасываем её в норму
	if mVal, _ := strconv.Atoi(metric); mVal >= 1000 {
		_ = runCmdWindows("route", "change", "0.0.0.0", "mask", "0.0.0.0", gw, "metric", "35")
		logf(fmt.Sprintf("Сброшена завышенная метрика физического шлюза %s (%s -> 35)", gw, metric))
	}

	// Exclude routes — VK IPs, TURN IPs, and user custom bypass CIDRs go via physical gateway
	w.lastTurnIPs = turnIPs
	excludes := buildExcludeRoutes(turnIPs, opts, logf)

	// Reconcile: динамически удаляем любые старые/зависшие маршруты, которых нет в текущем excludes
	cleanupStaleExcludeRoutesWindows(logf, excludes)

	if !addExcludeRoutesWindowsFast(excludes, gw) {
		for _, cidr := range excludes {
			ip, mask, err := parseCIDR(cidr)
			if err != nil {
				continue
			}
			_ = runCmdWindows("route", "add", ip, "mask", mask, gw)
		}
	}
	w.activeExcludeRoutes = excludes

	// Add AllowedIPs routes via the WG interface (store=active чтобы не оставлять persistent-маршруты)
	var tunnelRoutes []string
	for _, cidr := range allowedIPs {
		if cidr == "0.0.0.0/0" {
			// Разбиваем 0.0.0.0/0 на 0.0.0.0/1 и 128.0.0.0/1 (стандарт wg-quick).
			// Префикс /1 всегда выигрывает у 0.0.0.0/0 физического шлюза,
			// благодаря чему не требуется менять метрику физического шлюза и не рвутся сокеты Windows!
			for _, half := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
				if err := runCmdWindows("netsh", "interface", "ip", "add", "route", half, wgIface, "store=active"); err != nil {
					logf(fmt.Sprintf("netsh add route %s failed: %v", half, err))
				}
				tunnelRoutes = append(tunnelRoutes, half)
			}
			continue
		}
		if err := runCmdWindows("netsh", "interface", "ip", "add", "route", cidr, wgIface, "store=active"); err != nil {
			logf(fmt.Sprintf("netsh add route %s failed: %v", cidr, err))
		}
		tunnelRoutes = append(tunnelRoutes, cidr)
	}
	w.activeRoutes = tunnelRoutes

	logf(fmt.Sprintf("Туннель %s поднят, AllowedIPs: %v", wgIface, tunnelRoutes))
	return nil
}

func (w *WG) teardownWindows() {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()
	w.teardownWindowsLocked()
}

func (w *WG) teardownWindowsLocked() {
	if w.activeDevice == nil && w.activeTun == nil {
		return
	}

	w.physGW = ""
	w.physMetric = ""

	// Delete exclude routes
	for _, cidr := range w.activeExcludeRoutes {
		ip, _, _ := parseCIDR(cidr)
		if ip != "" {
			_ = runCmdWindows("route", "delete", ip)
		}
	}
	w.activeExcludeRoutes = nil

	// Delete tunnel routes explicitly to prevent Windows routing table corruption
	for _, cidr := range w.activeRoutes {
		_ = runCmdWindows("netsh", "interface", "ip", "delete", "route", cidr, wgIface)
	}
	w.activeRoutes = nil
	_ = runCmdWindows("netsh", "interface", "ipv6", "delete", "route", "::/0", wgIface)

	// Полная динамическая зачистка любых оставшихся несистемных маршрутов (включая старые persistent /1)
	cleanupStaleExcludeRoutesWindows(nil, nil)

	// Close WireGuard device
	if w.activeDevice != nil {
		w.activeDevice.Close()
		w.activeDevice = nil
	}

	// Close TUN device (releases wintun adapter, tunnel routes disappear with it)
	if w.activeTun != nil {
		w.activeTun.Close()
		w.activeTun = nil
	}

	// Close Proxy Server if active
	if w.activeProxy != nil {
		_ = w.activeProxy.Close()
		w.activeProxy = nil
	}
}

func (w *WG) applyProxyLocked(conf string, opts WGOptions, logf wgLogFunc) error {
	addr, mtuStr, _, wgConf := parseWGConfig(conf)
	if addr == "" {
		return fmt.Errorf("Address not found in wg config")
	}

	mtu := 1280
	if mtuStr != "" {
		fmt.Sscanf(mtuStr, "%d", &mtu)
	}
	if mtu < 576 {
		mtu = 1280
	} else if mtu > 1500 {
		mtu = 1500
	}

	ipStr := strings.Split(addr, "/")[0]
	localIP, err := netip.ParseAddr(ipStr)
	if err != nil {
		return fmt.Errorf("parse local IP %s: %w", ipStr, err)
	}

	dnsIP, _ := netip.ParseAddr("77.88.8.8")
	if len(opts.DNSServers) > 0 {
		if d, err := netip.ParseAddr(opts.DNSServers[0]); err == nil {
			dnsIP = d
		}
	}

	logf(fmt.Sprintf("Создание userspace Netstack адаптера (IP: %s, DNS: %s, MTU: %d)", localIP, dnsIP, mtu))
	tunDev, tnet, err := netstack.CreateNetTUN([]netip.Addr{localIP}, []netip.Addr{dnsIP}, mtu)
	if err != nil {
		return fmt.Errorf("create netstack TUN: %w", err)
	}
	w.activeTun = tunDev

	logger := &device.Logger{
		Verbosef: func(format string, args ...interface{}) {},
		Errorf:   func(format string, args ...interface{}) { logf(fmt.Sprintf(format, args...)) },
	}
	dev := device.NewDevice(tunDev, conn.NewDefaultBind(), logger)
	w.activeDevice = dev

	uapi := uapiConf(wgConf)
	logf("Применение WireGuard конфига к Netstack")
	if err := dev.IpcSetOperation(strings.NewReader(uapi)); err != nil {
		return fmt.Errorf("IpcSet: %w", err)
	}

	if err := dev.Up(); err != nil {
		return fmt.Errorf("device up: %w", err)
	}

	port := opts.ProxyPort
	if port <= 0 {
		port = 10808
	}
	proxy, err := startProxyServer(tnet, opts, logf)
	if err != nil {
		return fmt.Errorf("start proxy: %w", err)
	}
	w.activeProxy = proxy
	logf(fmt.Sprintf("Прокси активен: SOCKS5 / HTTP прокси на %s", proxy.Addr()))
	logf("Режим Прокси: системные сетевые маршруты и адаптеры Windows не затронуты")
	return nil
}

func buildExcludeRoutes(turnIPs []string, opts WGOptions, logf wgLogFunc) []string {
	var excludes []string
	for _, ip := range turnIPs {
		ip = strings.TrimSpace(ip)
		if ip != "" {
			excludes = append(excludes, ip+"/32")
		}
	}
	excludes = append(excludes, vkExcludeCIDRs...)
	if opts.BypassRuSites {
		excludes = append(excludes, ruWhitelistCIDRs...)
	}
	if opts.RoutingMode != "global" && len(opts.DirectDomains) > 0 {
		resolvedIPs := resolveDirectDomains(opts.DirectDomains, logf)
		for _, ip := range resolvedIPs {
			excludes = append(excludes, ip+"/32")
		}
	}
	for _, cidr := range opts.CustomExcludes {
		if c := strings.TrimSpace(cidr); c != "" {
			excludes = append(excludes, c)
		}
	}
	// Не исключаем публичные/системные DNS-серверы (1.1.1.1, 8.8.8.8, opts.DNSServers),
	// чтобы DNS-запросы Windows не утекали в открытом виде к провайдеру в обход VPN.
	// Внутренний резолвер ядра для VK Calls использует IP_UNICAST_IF напрямую через физический адаптер.
	return excludes
}

// SyncExcludeRoutes динамически синхронизирует маршруты исключений обхода VPN
// при изменении настроек пользователем прямо во время активного подключения.
func (w *WG) SyncExcludeRoutes(opts WGOptions, logf wgLogFunc) {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()

	if w.activeDevice == nil && w.activeTun == nil && w.activeProxy == nil {
		return
	}

	if w.activeProxy != nil {
		w.activeProxy.UpdateRules(opts)
		if logf != nil {
			logf("Правила прокси обновлены в реальном времени")
		}
		return
	}

	if runtime.GOOS != "windows" || w.physGW == "" {
		return
	}

	gw := w.physGW
	excludes := buildExcludeRoutes(w.lastTurnIPs, opts, logf)

	cleanupStaleExcludeRoutesWindows(logf, excludes)
	if !addExcludeRoutesWindowsFast(excludes, gw) {
		for _, cidr := range excludes {
			ip, mask, err := parseCIDR(cidr)
			if err != nil {
				continue
			}
			_ = runCmdWindows("route", "add", ip, "mask", mask, gw)
		}
	}
	w.activeExcludeRoutes = excludes
	if logf != nil {
		logf(fmt.Sprintf("Маршруты обхода VPN синхронизированы в реальном времени (активно: %d)", len(excludes)))
	}
}

func SyncExcludeRoutes(opts WGOptions, logf wgLogFunc) {
	wg.SyncExcludeRoutes(opts, logf)
}

func resolveDirectDomains(domains []string, logf wgLogFunc) []string {
	var namesToResolve []string
	for _, d := range domains {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		if strings.HasPrefix(d, "*.") {
			base := d[2:]
			namesToResolve = append(namesToResolve, base)
			for _, sub := range []string{"www", "api", "cdn", "cdn1", "m", "st", "ir", "seller"} {
				namesToResolve = append(namesToResolve, sub+"."+base)
			}
		} else {
			namesToResolve = append(namesToResolve, d)
			if !strings.HasPrefix(d, "www.") && strings.Count(d, ".") == 1 {
				namesToResolve = append(namesToResolve, "www."+d)
			}
		}
	}

	uniqueNames := make(map[string]struct{})
	for _, n := range namesToResolve {
		uniqueNames[n] = struct{}{}
	}

	var mu sync.Mutex
	ipSet := make(map[string]struct{})

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	resolver := &net.Resolver{}
	sem := make(chan struct{}, 15)
	var wg sync.WaitGroup

	for name := range uniqueNames {
		wg.Add(1)
		go func(host string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			subCtx, subCancel := context.WithTimeout(ctx, 3*time.Second)
			defer subCancel()

			ips, err := resolver.LookupIP(subCtx, "ip4", host)
			if err != nil {
				return
			}
			mu.Lock()
			for _, ip := range ips {
				if ip4 := ip.To4(); ip4 != nil {
					ipSet[ip4.String()] = struct{}{}
				}
			}
			mu.Unlock()
		}(name)
	}

	wg.Wait()

	result := make([]string, 0, len(ipSet))
	for ip := range ipSet {
		result = append(result, ip)
	}
	if logf != nil {
		logf(fmt.Sprintf("Прямые домены: зарезолвлено %d IP-адресов для %d хостов", len(result), len(uniqueNames)))
	}
	return result
}

func extractWintun() error {
	if wintunDLLData == nil {
		return fmt.Errorf("wintun.dll not embedded")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dst := filepath.Join(filepath.Dir(exe), "wintun.dll")
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	return os.WriteFile(dst, wintunDLLData, 0644)
}

func uapiConf(wgConf string) string {
	var sb strings.Builder
	inPeer := false
	for _, line := range strings.Split(wgConf, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if trimmed == "[Interface]" {
			inPeer = false
			continue
		}
		if trimmed == "[Peer]" {
			if inPeer {
				sb.WriteString("\n")
			}
			inPeer = true
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.TrimSpace(parts[1])

		switch key {
		case "privatekey":
			sb.WriteString("private_key=" + toHex(val) + "\n")
		case "listenport":
			sb.WriteString("listen_port=" + val + "\n")
		case "publickey":
			sb.WriteString("public_key=" + toHex(val) + "\n")
		case "presharedkey":
			sb.WriteString("preshared_key=" + toHex(val) + "\n")
		case "endpoint":
			sb.WriteString("endpoint=" + val + "\n")
		case "allowedips":
			for _, cidr := range strings.Split(val, ",") {
				if c := strings.TrimSpace(cidr); c != "" {
					sb.WriteString("allowed_ip=" + c + "\n")
				}
			}
		case "persistentkeepalive":
			sb.WriteString("persistent_keepalive_interval=" + val + "\n")
		}
	}
	sb.WriteString("\n")
	return sb.String()
}

func toHex(b64 string) string {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return b64
	}
	return hex.EncodeToString(raw)
}

func runCmdWindows(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %v: %w — %s", name, args, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func waitDefaultGatewayWindows(maxWait time.Duration) (string, string) {
	deadline := time.Now().Add(maxWait)
	for {
		if gw, metric := defaultGatewayWindows(); gw != "" {
			return gw, metric
		}
		if time.Now().After(deadline) {
			return "", ""
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func defaultGatewayWindows() (string, string) {
	if gw, metric, ok := defaultGatewayInfoWindows(); ok && gw != "" {
		return gw, metric
	}
	cmd := exec.Command("cmd", "/c", "route print 0.0.0.0")
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 5 && fields[0] == "0.0.0.0" && fields[1] == "0.0.0.0" {
			gw := fields[2]
			if strings.EqualFold(gw, "on-link") || strings.HasPrefix(gw, "10.66.66.") {
				continue
			}
			if strings.HasPrefix(fields[3], "10.66.66.") {
				continue
			}
			return gw, fields[4]
		}
	}
	return "", ""
}

func parseCIDR(cidr string) (ip, mask string, err error) {
	parts := strings.SplitN(cidr, "/", 2)
	if len(parts) != 2 {
		return cidr, "255.255.255.255", nil
	}
	ip = parts[0]
	var prefix int
	if _, e := fmt.Sscanf(parts[1], "%d", &prefix); e != nil || prefix < 0 || prefix > 32 {
		return "", "", fmt.Errorf("invalid prefix %q", parts[1])
	}
	var m uint32
	if prefix > 0 {
		m = ^uint32(0) << (32 - prefix)
	}
	mask = fmt.Sprintf("%d.%d.%d.%d", m>>24, (m>>16)&0xff, (m>>8)&0xff, m&0xff)
	return ip, mask, nil
}

// ═══════════════════════════════════════════════════
// Exported wrappers for testing
// ═══════════════════════════════════════════════════

func ParseWGConfig(conf string) (addr, mtu string, allowedIPs []string, wgConf string) {
	return parseWGConfig(conf)
}

func LocalDNSServers() []string {
	return localDNSServers()
}

func DefaultGatewayLinux() string {
	return defaultGatewayLinux()
}

func UapiConf(wgConf string) string {
	return uapiConf(wgConf)
}

func ToHex(b64 string) string {
	return toHex(b64)
}

func ParseCIDR(cidr string) (ip, mask string, err error) {
	return parseCIDR(cidr)
}
