package core

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"
)

var errNoInternet = errors.New("нет подключения к интернету")

var defaultConnectivityTargets = []string{
	"77.88.8.8:53",
	"1.1.1.1:443",
	"93.186.225.205:443",
}

// checkInternetConnectivity проверяет наличие реального выхода в интернет по физическому
// интерфейсу (минуя pwdtt-wg). Возвращает nil, как только хотя бы один TCP-зонд ответит.
func checkInternetConnectivity(ctx context.Context) error {
	return checkTargetsConnectivity(ctx, defaultConnectivityTargets, 2500*time.Millisecond)
}

func checkTargetsConnectivity(ctx context.Context, targets []string, timeout time.Duration) error {
	if len(targets) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	physicalDialer := &net.Dialer{
		Timeout: timeout,
		Control: bindPhysicalControl(),
	}
	loopbackDialer := &net.Dialer{
		Timeout: timeout,
	}

	resCh := make(chan error, len(targets))
	var wg sync.WaitGroup
	for _, addr := range targets {
		wg.Add(1)
		go func(target string) {
			defer wg.Done()
			d := physicalDialer
			if host, _, err := net.SplitHostPort(target); err == nil {
				if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
					d = loopbackDialer
				}
			}
			conn, err := d.DialContext(probeCtx, "tcp", target)
			if err == nil {
				_ = conn.Close()
				resCh <- nil
				return
			}
			resCh <- err
		}(addr)
	}

	go func() {
		wg.Wait()
		close(resCh)
	}()

	for err := range resCh {
		if err == nil {
			cancel()
			return nil
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errNoInternet
}
