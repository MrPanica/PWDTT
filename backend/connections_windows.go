//go:build windows

package backend

import (
	"bufio"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	modiphlpapi             = syscall.NewLazyDLL("iphlpapi.dll")
	procGetExtendedTcpTable = modiphlpapi.NewProc("GetExtendedTcpTable")
	procGetExtendedUdpTable = modiphlpapi.NewProc("GetExtendedUdpTable")
	procGetIfEntry2         = modiphlpapi.NewProc("GetIfEntry2")

	modKernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procCreateToolhelp32Snapshot = modKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW          = modKernel32.NewProc("Process32FirstW")
	procProcess32NextW           = modKernel32.NewProc("Process32NextW")
)

type processEntry32W struct {
	dwSize              uint32
	cntUsage            uint32
	th32ProcessID       uint32
	th32DefaultHeapID   uintptr
	th32ModuleID        uint32
	cntThreads          uint32
	th32ParentProcessID uint32
	pcPriClassBase      int32
	dwFlags             uint32
	szExeFile           [260]uint16
}

type mibTcpRowOwnerPid struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPid  uint32
}

type mibTcp6RowOwnerPid struct {
	LocalAddr     [16]byte
	LocalScopeId  uint32
	LocalPort     uint32
	RemoteAddr    [16]byte
	RemoteScopeId uint32
	RemotePort    uint32
	State         uint32
	OwningPid     uint32
}

type mibUdpRowOwnerPid struct {
	LocalAddr uint32
	LocalPort uint32
	OwningPid uint32
}

type mibUdp6RowOwnerPid struct {
	LocalAddr    [16]byte
	LocalScopeId uint32
	LocalPort    uint32
	OwningPid    uint32
}

type mibIfRow2 struct {
	InterfaceLuid               uint64
	InterfaceIndex              uint32
	InterfaceGuid               [16]byte
	Alias                       [257]uint16
	Description                 [257]uint16
	PhysicalAddressLength       uint32
	PhysicalAddress             [32]byte
	PermanentPhysicalAddress    [32]byte
	Mtu                         uint32
	Type                        uint32
	TunnelType                  uint32
	MediaType                   uint32
	PhysicalMediumType          uint32
	AccessType                  uint32
	DirectionType               uint32
	InterfaceAndOperStatusFlags uint32
	OperStatus                  uint32
	AdminStatus                 uint32
	MediaConnectState           uint32
	NetworkGuid                 [16]byte
	ConnectionType              uint32
	_padding                    [4]byte
	TransmitLinkSpeed           uint64
	ReceiveLinkSpeed            uint64
	InOctets                    uint64
	InUcastPkts                 uint64
	InNUcastPkts                uint64
	InDiscards                  uint64
	InErrors                    uint64
	InUnknownProtos             uint64
	InUcastOctets               uint64
	InMulticastOctets           uint64
	InBroadcastOctets           uint64
	OutOctets                   uint64
	OutUcastPkts                uint64
	OutNUcastPkts               uint64
	OutDiscards                 uint64
	OutErrors                   uint64
	OutUcastOctets              uint64
	OutMulticastOctets          uint64
	OutBroadcastOctets          uint64
	OutQLen                     uint64
}

func getProcessNameMap() map[uint32]string {
	h, _, _ := procCreateToolhelp32Snapshot.Call(0x00000002, 0) // TH32CS_SNAPPROCESS
	if h == uintptr(syscall.InvalidHandle) {
		return map[uint32]string{0: "System Idle", 4: "System"}
	}
	defer syscall.CloseHandle(syscall.Handle(h))

	res := make(map[uint32]string)
	res[0] = "System Idle"
	res[4] = "System"

	var entry processEntry32W
	entry.dwSize = uint32(unsafe.Sizeof(entry))

	ret, _, _ := procProcess32FirstW.Call(h, uintptr(unsafe.Pointer(&entry)))
	for ret != 0 {
		name := syscall.UTF16ToString(entry.szExeFile[:])
		if name != "" {
			res[entry.th32ProcessID] = name
		}
		ret, _, _ = procProcess32NextW.Call(h, uintptr(unsafe.Pointer(&entry)))
	}
	return res
}

func intToIPv4(ip uint32) net.IP {
	return net.IPv4(byte(ip), byte(ip>>8), byte(ip>>16), byte(ip>>24))
}

func portFromUint32(p uint32) uint16 {
	return uint16((p&0xFF)<<8 | (p >> 8))
}

func tcpStateToString(state uint32) string {
	switch state {
	case 1:
		return "CLOSED"
	case 2:
		return "LISTEN"
	case 3:
		return "SYN_SENT"
	case 4:
		return "SYN_RCVD"
	case 5:
		return "ESTABLISHED"
	case 6:
		return "FIN_WAIT1"
	case 7:
		return "FIN_WAIT2"
	case 8:
		return "CLOSE_WAIT"
	case 9:
		return "CLOSING"
	case 10:
		return "LAST_ACK"
	case 11:
		return "TIME_WAIT"
	case 12:
		return "DELETE_TCB"
	default:
		return "UNKNOWN"
	}
}

// GetSystemConnections считывает активные TCP и UDP соединения Windows с именами процессов.
func GetSystemConnections(excludes []string, tunnelActive bool) ([]ConnectionInfo, error) {
	procMap := getProcessNameMap()
	var list []ConnectionInfo

	// 1. TCP IPv4 (AF_INET = 2, TCP_TABLE_OWNER_PID_ALL = 5)
	var size uint32
	procGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 1, 2, 5, 0)
	if size > 0 {
		buf := make([]byte, size)
		ret, _, _ := procGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 1, 2, 5, 0)
		if ret == 0 {
			num := *(*uint32)(unsafe.Pointer(&buf[0]))
			if num > 0 {
				rows := unsafe.Slice((*mibTcpRowOwnerPid)(unsafe.Pointer(&buf[4])), num)
				for _, r := range rows {
					stateStr := tcpStateToString(r.State)
					remoteIP := intToIPv4(r.RemoteAddr).String()
					remotePort := portFromUint32(r.RemotePort)
					localIP := intToIPv4(r.LocalAddr).String()
					localPort := portFromUint32(r.LocalPort)

					route, reason := DetermineRoute(remoteIP, excludes, tunnelActive)
					if strings.HasPrefix(localIP, "10.66.") {
						route = "tunnel"
						reason = "Туннель VPN (pwdtt-wg)"
					}

					procName := procMap[r.OwningPid]
					if procName == "" {
						procName = fmt.Sprintf("PID %d", r.OwningPid)
					}

					list = append(list, ConnectionInfo{
						PID:         r.OwningPid,
						Process:     procName,
						Protocol:    "TCP",
						LocalAddr:   fmt.Sprintf("%s:%d", localIP, localPort),
						RemoteAddr:  fmt.Sprintf("%s:%d", remoteIP, remotePort),
						RemoteHost:  IdentifyKnownHost(remoteIP),
						State:       stateStr,
						Route:       route,
						RouteReason: reason,
					})
				}
			}
		}
	}

	// 2. TCP IPv6 (AF_INET6 = 23, TCP_TABLE_OWNER_PID_ALL = 5)
	size = 0
	procGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 1, 23, 5, 0)
	if size > 0 {
		buf := make([]byte, size)
		ret, _, _ := procGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 1, 23, 5, 0)
		if ret == 0 {
			num := *(*uint32)(unsafe.Pointer(&buf[0]))
			if num > 0 {
				rows := unsafe.Slice((*mibTcp6RowOwnerPid)(unsafe.Pointer(&buf[4])), num)
				for _, r := range rows {
					stateStr := tcpStateToString(r.State)
					remoteIP := net.IP(r.RemoteAddr[:]).String()
					remotePort := portFromUint32(r.RemotePort)
					localIP := net.IP(r.LocalAddr[:]).String()
					localPort := portFromUint32(r.LocalPort)

					route, reason := DetermineRoute(remoteIP, excludes, tunnelActive)
					if strings.HasPrefix(localIP, "10.66.") {
						route = "tunnel"
						reason = "Туннель VPN (pwdtt-wg)"
					}

					procName := procMap[r.OwningPid]
					if procName == "" {
						procName = fmt.Sprintf("PID %d", r.OwningPid)
					}

					list = append(list, ConnectionInfo{
						PID:         r.OwningPid,
						Process:     procName,
						Protocol:    "TCP",
						LocalAddr:   fmt.Sprintf("[%s]:%d", localIP, localPort),
						RemoteAddr:  fmt.Sprintf("[%s]:%d", remoteIP, remotePort),
						RemoteHost:  IdentifyKnownHost(remoteIP),
						State:       stateStr,
						Route:       route,
						RouteReason: reason,
					})
				}
			}
		}
	}

	// 3. UDP IPv4 (AF_INET = 2, UDP_TABLE_OWNER_PID = 1)
	size = 0
	procGetExtendedUdpTable.Call(0, uintptr(unsafe.Pointer(&size)), 1, 2, 1, 0)
	if size > 0 {
		buf := make([]byte, size)
		ret, _, _ := procGetExtendedUdpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 1, 2, 1, 0)
		if ret == 0 {
			num := *(*uint32)(unsafe.Pointer(&buf[0]))
			if num > 0 {
				rows := unsafe.Slice((*mibUdpRowOwnerPid)(unsafe.Pointer(&buf[4])), num)
				for _, r := range rows {
					localIP := intToIPv4(r.LocalAddr).String()
					localPort := portFromUint32(r.LocalPort)

					procName := procMap[r.OwningPid]
					if procName == "" {
						procName = fmt.Sprintf("PID %d", r.OwningPid)
					}

					list = append(list, ConnectionInfo{
						PID:         r.OwningPid,
						Process:     procName,
						Protocol:    "UDP",
						LocalAddr:   fmt.Sprintf("%s:%d", localIP, localPort),
						RemoteAddr:  "*:*",
						State:       "UDP",
						Route:       "local",
						RouteReason: "Слушающий сокет (UDP)",
					})
				}
			}
		}
	}

	return list, nil
}

// GetInterfaceTraffic возвращает входящие и исходящие байты туннеля WireGuard (pwdtt-wg).
func GetInterfaceTraffic() (rx uint64, tx uint64, err error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return 0, 0, err
	}

	var wgIndex uint32
	for _, iface := range ifaces {
		if strings.EqualFold(iface.Name, wgIface) {
			wgIndex = uint32(iface.Index)
			break
		}
	}

	if wgIndex == 0 {
		// Туннель не поднят
		return 0, 0, nil
	}

	var row mibIfRow2
	row.InterfaceIndex = wgIndex
	ret, _, _ := procGetIfEntry2.Call(uintptr(unsafe.Pointer(&row)))
	if ret != 0 {
		return 0, 0, fmt.Errorf("GetIfEntry2 code: %d", ret)
	}

	return row.InOctets, row.OutOctets, nil
}

// PollWindowsDNSCache опрашивает кэш DNS клиента Windows (ipconfig /displaydns) в фоне раз в 3 секунды.
func PollWindowsDNSCache() {
	dnsCacheMu.Lock()
	if time.Since(lastDNSPoll) < 3*time.Second {
		dnsCacheMu.Unlock()
		return
	}
	lastDNSPoll = time.Now()
	dnsCacheMu.Unlock()

	go func() {
		cmd := exec.Command("ipconfig", "/displaydns")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		out, err := cmd.Output()
		if err != nil {
			return
		}

		mappings := ParseDisplayDNS(string(out))
		PopulateDNSCache(mappings)
	}()
}

// ParseDisplayDNS парсит вывод ipconfig /displaydns и сопоставляет IP с исходными именами записей.
func ParseDisplayDNS(output string) map[string]string {
	result := make(map[string]string)
	scanner := bufio.NewScanner(strings.NewReader(output))
	var currentRecord string

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		lower := strings.ToLower(line)
		if strings.Contains(lower, "record name") || strings.Contains(lower, "имя записи") {
			parts := strings.Split(line, ":")
			if len(parts) >= 2 {
				currentRecord = strings.TrimSpace(parts[len(parts)-1])
			}
			continue
		}

		if currentRecord != "" && (strings.Contains(lower, "record") || strings.Contains(lower, "запись")) {
			parts := strings.Split(line, ":")
			if len(parts) >= 2 {
				val := strings.TrimSpace(parts[len(parts)-1])
				val = strings.Trim(val, "[] \t\r\n")
				if ip := net.ParseIP(val); ip != nil && !ip.IsLoopback() && !ip.IsUnspecified() && !ip.IsPrivate() {
					result[val] = currentRecord
				}
			}
		}
	}
	return result
}
