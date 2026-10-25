//go:build !windows

package backend

func cleanupStaleExcludeRoutesWindows(_ wgLogFunc, _ []string) {}
