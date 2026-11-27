//go:build !windows

package backend

func cleanupStaleExcludeRoutesWindows(_ wgLogFunc, _ []string) {}

func defaultGatewayInfoWindows() (string, string, bool) { return "", "", false }

func addExcludeRoutesWindowsFast(_ []string, _ string) bool { return false }
