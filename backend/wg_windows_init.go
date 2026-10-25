//go:build windows

package backend

import (
	"fmt"
	"net"
	"os/exec"
	"strings"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/tun"
)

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
		// Пример: No Manual 1 198.51.100.213/32 7 192.0.2.1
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
