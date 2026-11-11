//go:build !windows

package core

import "syscall"

func bindPhysicalControl() func(network, address string, c syscall.RawConn) error {
	return nil
}
