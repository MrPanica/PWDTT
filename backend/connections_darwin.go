//go:build darwin

package backend

// GetSystemConnections для macOS (заглушка/совместимость).
func GetSystemConnections(excludes []string, tunnelActive bool) ([]ConnectionInfo, error) {
	return []ConnectionInfo{}, nil
}

// GetInterfaceTraffic для macOS.
func GetInterfaceTraffic() (rx uint64, tx uint64, err error) {
	return 0, 0, nil
}

func PollWindowsDNSCache() {}
