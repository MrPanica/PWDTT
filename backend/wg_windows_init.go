//go:build windows

package backend

import (
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/tun"
)

func init() {
	// Фиксируем GUID для Wintun, чтобы избежать создания новых адаптеров.
	guid, _ := windows.GUIDFromString("{59B518DA-F85C-4DF7-BEE7-4B29E3063C43}")
	tun.WintunStaticRequestedGUID = &guid
}

func cleanupStaleExcludeRoutesWindows(logf wgLogFunc) {
	staleTargets := []string{
		"198.51.100.213",
		"198.51.100.185",
		"198.51.100.0",
		"203.0.113.232",
		"203.0.113.0",
	}
	for _, ip := range staleTargets {
		_ = runCmdWindows("route", "delete", ip)
	}
	if logf != nil {
		logf("Очистка устаревших прямых маршрутов CustomServer выполнена")
	}
}
