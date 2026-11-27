//go:build windows

package backend

import (
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/tun"
)

var (
	procGetIpForwardTableWG    = modiphlpapi.NewProc("GetIpForwardTable")
	procCreateIpForwardEntryWG = modiphlpapi.NewProc("CreateIpForwardEntry")
)

type mibIpForwardRowWG struct {
	ForwardDest      uint32
	ForwardMask      uint32
	ForwardPolicy    uint32
	ForwardNextHop   uint32
	ForwardIfIndex   uint32
	ForwardType      uint32
	ForwardProto     uint32
	ForwardAge       uint32
	ForwardNextHopAS uint32
	ForwardMetric1   uint32
	ForwardMetric2   uint32
	ForwardMetric3   uint32
	ForwardMetric4   uint32
	ForwardMetric5   uint32
}

// defaultGatewayInfoWindows быстро определяет шлюз по умолчанию (0.0.0.0/0) через iphlpapi.dll
// без запуска дочернего cmd.exe/route.exe и фильтрацией виртуального адаптера pwdtt-wg.
func defaultGatewayInfoWindows() (string, string, bool) {
	var size uint32
	_, _, _ = procGetIpForwardTableWG.Call(0, uintptr(unsafe.Pointer(&size)), 1)
	if size == 0 {
		return "", "", false
	}
	buf := make([]byte, size)
	ret, _, _ := procGetIpForwardTableWG.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 1)
	if ret != 0 {
		return "", "", false
	}
	num := *(*uint32)(unsafe.Pointer(&buf[0]))
	if num == 0 {
		return "", "", false
	}

	vpnIdx := make(map[uint32]bool)
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if strings.EqualFold(iface.Name, wgIface) {
				vpnIdx[uint32(iface.Index)] = true
				continue
			}
			if addrs, err := iface.Addrs(); err == nil {
				for _, a := range addrs {
					if strings.HasPrefix(a.String(), "10.66.66.") {
						vpnIdx[uint32(iface.Index)] = true
						break
					}
				}
			}
		}
	}

	rows := unsafe.Slice((*mibIpForwardRowWG)(unsafe.Pointer(&buf[4])), num)
	var bestGW string
	var bestMetric uint32
	found := false

	for _, r := range rows {
		if r.ForwardDest != 0 || r.ForwardMask != 0 || r.ForwardNextHop == 0 || r.ForwardType == 2 {
			continue
		}
		if vpnIdx[r.ForwardIfIndex] {
			continue
		}
		gw := intToIPv4(r.ForwardNextHop).String()
		if strings.HasPrefix(gw, "10.66.66.") || strings.HasPrefix(gw, "127.") {
			continue
		}
		if !found || r.ForwardMetric1 < bestMetric {
			bestGW = gw
			bestMetric = r.ForwardMetric1
			found = true
		}
	}
	if !found {
		return "", "", false
	}
	return bestGW, strconv.FormatUint(uint64(bestMetric), 10), true
}

func init() {
	// Фиксируем GUID для Wintun, чтобы избежать создания новых адаптеров.
	guid, _ := windows.GUIDFromString("{59B518DA-F85C-4DF7-BEE7-4B29E3063C43}")
	tun.WintunStaticRequestedGUID = &guid
}

type windowsManualRoute struct {
	Prefix  string
	DestIP  string
	Gateway string
}

// getWindowsManualRoutes возвращает все несистемные динамические маршруты через шлюзы,
// созданные командами route add / netsh (Publish=No, Type=Manual, кроме 0.0.0.0/0).
func getWindowsManualRoutes() []windowsManualRoute {
	cmd := exec.Command("netsh", "interface", "ipv4", "show", "route")
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}

	var routes []windowsManualRoute
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		// Ожидаемый формат netsh: Publish Type Met Prefix Idx Gateway
		// Пример: No Manual 1 198.51.100.1/32 7 192.0.2.1
		if len(fields) >= 6 &&
			strings.EqualFold(fields[0], "No") &&
			strings.EqualFold(fields[1], "Manual") &&
			fields[3] != "0.0.0.0/0" {

			prefix := fields[3]
			gw := fields[5]
			if net.ParseIP(gw) == nil {
				continue
			}
			destIP := strings.Split(prefix, "/")[0]
			if net.ParseIP(destIP) == nil {
				continue
			}

			routes = append(routes, windowsManualRoute{
				Prefix:  prefix,
				DestIP:  destIP,
				Gateway: gw,
			})
		}
	}
	return routes
}

// cleanupStaleExcludeRoutesWindows динамически находит и удаляет любые зависшие статические маршруты
// прошлых запусков, крашей или смены сетей. Если передан keepCIDRs, удаляются только те маршруты,
// которых нет в текущем активном наборе (если keepCIDRs == nil или пуст — удаляются все несистемные маршруты).
func cleanupStaleExcludeRoutesWindows(logf wgLogFunc, keepCIDRs []string) {
	if len(keepCIDRs) == 0 {
		_ = runCmdWindows("route", "delete", "0.0.0.0", "mask", "128.0.0.0")
		_ = runCmdWindows("route", "delete", "128.0.0.0", "mask", "128.0.0.0")
		_ = runCmdWindows("netsh", "interface", "ipv6", "delete", "route", "::/0", wgIface)
	}
	existingRoutes := getWindowsManualRoutes()
	if len(existingRoutes) == 0 {
		return
	}

	keepMap := make(map[string]bool)
	for _, c := range keepCIDRs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		keepMap[c] = true
		ip, _, _ := parseCIDR(c)
		if ip != "" {
			keepMap[ip] = true
		}
	}

	cleaned := 0
	for _, r := range existingRoutes {
		// Если маршрут входит в список нужных прямо сейчас — оставляем его
		if len(keepMap) > 0 && (keepMap[r.Prefix] || keepMap[r.DestIP]) {
			continue
		}

		_ = runCmdWindows("route", "delete", r.DestIP)
		cleaned++
	}

	if cleaned > 0 && logf != nil {
		logf(fmt.Sprintf("Очищено %d зависших несистемных маршрутов Windows", cleaned))
	}
}

func ipv4BytesToDWORD(ip net.IP) (uint32, bool) {
	ip4 := ip.To4()
	if ip4 == nil {
		return 0, false
	}
	return uint32(ip4[0]) | uint32(ip4[1])<<8 | uint32(ip4[2])<<16 | uint32(ip4[3])<<24, true
}

// addExcludeRoutesWindowsFast добавляет маршруты исключений через CreateIpForwardEntry (iphlpapi.dll)
// без порождения ~80-100 дочерних процессов route.exe, ускоряя поднятие туннеля на 10-15 секунд.
func addExcludeRoutesWindowsFast(cidrs []string, gw string) bool {
	if len(cidrs) == 0 {
		return true
	}
	gwU32, ok := ipv4BytesToDWORD(net.ParseIP(gw))
	if !ok {
		return false
	}

	var size uint32
	_, _, _ = procGetIpForwardTableWG.Call(0, uintptr(unsafe.Pointer(&size)), 1)
	if size == 0 {
		return false
	}
	buf := make([]byte, size)
	ret, _, _ := procGetIpForwardTableWG.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 1)
	if ret != 0 {
		return false
	}
	num := *(*uint32)(unsafe.Pointer(&buf[0]))
	if num == 0 {
		return false
	}

	rows := unsafe.Slice((*mibIpForwardRowWG)(unsafe.Pointer(&buf[4])), num)
	var gwIfIdx, gwMetric uint32
	found := false
	for _, r := range rows {
		if r.ForwardDest == 0 && r.ForwardMask == 0 && r.ForwardNextHop == gwU32 && r.ForwardType != 2 {
			gwIfIdx = r.ForwardIfIndex
			gwMetric = r.ForwardMetric1
			found = true
			break
		}
	}
	if !found || gwIfIdx == 0 {
		return false
	}

	const (
		mibIPRouteTypeIndirect = 4
		mibIPProtoNetMgmt      = 3
		errObjectAlreadyExists = 5010
	)
	for _, cidr := range cidrs {
		ipStr, maskStr, err := parseCIDR(cidr)
		if err != nil {
			continue
		}
		destU32, ok1 := ipv4BytesToDWORD(net.ParseIP(ipStr))
		maskU32, ok2 := ipv4BytesToDWORD(net.ParseIP(maskStr))
		if !ok1 || !ok2 {
			continue
		}
		row := mibIpForwardRowWG{
			ForwardDest:    destU32,
			ForwardMask:    maskU32,
			ForwardNextHop: gwU32,
			ForwardIfIndex: gwIfIdx,
			ForwardType:    mibIPRouteTypeIndirect,
			ForwardProto:   mibIPProtoNetMgmt,
			ForwardMetric1: gwMetric,
		}
		r, _, _ := procCreateIpForwardEntryWG.Call(uintptr(unsafe.Pointer(&row)))
		if r != 0 && r != errObjectAlreadyExists {
			_ = runCmdWindows("route", "add", ipStr, "mask", maskStr, gw)
		}
	}
	return true
}
