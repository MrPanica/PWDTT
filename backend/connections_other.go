//go:build !windows && !darwin

package backend

// GetSystemConnections для других ОС (Linux и т.д.).
func GetSystemConnections(excludes []string, tunnelActive bool) ([]ConnectionInfo, error) {
	return []ConnectionInfo{}, nil
}

// GetInterfaceTraffic для других ОС.
func GetInterfaceTraffic() (rx uint64, tx uint64, err error) {
	return 0, 0, nil
}

func PollWindowsDNSCache() {}
