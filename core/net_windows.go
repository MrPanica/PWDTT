//go:build windows

package core

import (
	"fmt"
	"net"
	"strings"
	"syscall"
	"unsafe"
)

const ipUnicastIf = 31 // IP_UNICAST_IF из ws2ipdef.h (Windows)

var (
	modIphlpapiCore       = syscall.NewLazyDLL("iphlpapi.dll")
	procGetIpForwardTable = modIphlpapiCore.NewProc("GetIpForwardTable")
)

type mibIpForwardRow struct {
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

func ipv4FromDWORD(dw uint32) string {
	return fmt.Sprintf("%d.%d.%d.%d", byte(dw), byte(dw>>8), byte(dw>>16), byte(dw>>24))
}

func vpnInterfaceIndices() map[uint32]bool {
	res := make(map[uint32]bool)
	ifaces, err := net.Interfaces()
	if err != nil {
		return res
	}
	for _, iface := range ifaces {
		if strings.EqualFold(iface.Name, "pwdtt-wg") {
			res[uint32(iface.Index)] = true
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if strings.HasPrefix(a.String(), "10.66.66.") {
				res[uint32(iface.Index)] = true
				break
			}
		}
	}
	return res
}

// getPhysicalInterfaceIndexWindows возвращает индекс физического сетевого адаптера
// с маршрутом по умолчанию (0.0.0.0/0), исключая виртуальный адаптер pwdtt-wg.
func getPhysicalInterfaceIndexWindows() uint32 {
	var size uint32
	_, _, _ = procGetIpForwardTable.Call(0, uintptr(unsafe.Pointer(&size)), 1)
	if size == 0 {
		return 0
	}

	buf := make([]byte, size)
	ret, _, _ := procGetIpForwardTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 1)
	if ret != 0 {
		return 0
	}

	num := *(*uint32)(unsafe.Pointer(&buf[0]))
	if num == 0 {
		return 0
	}

	rows := unsafe.Slice((*mibIpForwardRow)(unsafe.Pointer(&buf[4])), num)
	vpnIdx := vpnInterfaceIndices()

	var bestIdx uint32
	var bestMetric uint32
	found := false

	for _, r := range rows {
		// Интересует только маршрут по умолчанию 0.0.0.0/0 со шлюзом (!= 0) и типом != INVALID (2)
		if r.ForwardDest != 0 || r.ForwardMask != 0 || r.ForwardNextHop == 0 || r.ForwardType == 2 {
			continue
		}
		if vpnIdx[r.ForwardIfIndex] {
			continue
		}
		gw := ipv4FromDWORD(r.ForwardNextHop)
		if strings.HasPrefix(gw, "10.66.66.") || strings.HasPrefix(gw, "127.") {
			continue
		}
		if !found || r.ForwardMetric1 < bestMetric {
			bestIdx = r.ForwardIfIndex
			bestMetric = r.ForwardMetric1
			found = true
		}
	}
	return bestIdx
}

// bindPhysicalControl привязывает исходящий сокет Windows напрямую к физическому
// сетевому интерфейсу через IP_UNICAST_IF, гарантируя невозможность петли маршрутизации
// через pwdtt-wg даже при сбое системной таблицы маршрутов.
func bindPhysicalControl() func(network, address string, c syscall.RawConn) error {
	return func(network, address string, c syscall.RawConn) error {
		switch network {
		case "udp", "udp4", "tcp", "tcp4":
		default:
			return nil
		}

		ifIdx := getPhysicalInterfaceIndexWindows()
		if ifIdx == 0 {
			return nil
		}

		// Windows IP_UNICAST_IF ожидает индекс интерфейса в network byte order (big-endian DWORD).
		beIdx := ((ifIdx & 0xff) << 24) | ((ifIdx & 0xff00) << 8) | ((ifIdx & 0xff0000) >> 8) | ((ifIdx >> 24) & 0xff)
		var sockErr error
		if err := c.Control(func(fd uintptr) {
			sockErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_IP, ipUnicastIf, int(beIdx))
		}); err != nil {
			return err
		}
		_ = sockErr // не роняем сокет на старых/нестандартных интерфейсах
		return nil
	}
}
