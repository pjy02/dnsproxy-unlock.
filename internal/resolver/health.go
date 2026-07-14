package resolver

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"time"
)

func Health(ctx context.Context, address string, port int, domain string) ([]string, time.Duration, error) {
	ip := net.ParseIP(address)
	if ip != nil && ip.IsUnspecified() {
		if ip.To4() != nil {
			address = "127.0.0.1"
		} else {
			address = "::1"
		}
	}
	target := net.JoinHostPort(address, strconv.Itoa(port))
	started := time.Now()
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: 3 * time.Second}
			return d.DialContext(ctx, "udp", target)
		},
	}
	result, err := r.LookupHost(ctx, domain)
	latency := time.Since(started)
	if err != nil {
		return nil, latency, fmt.Errorf("通过 %s 解析 %s 失败: %w", target, domain, err)
	}
	if len(result) == 0 {
		return nil, latency, fmt.Errorf("通过 %s 解析 %s 没有返回地址", target, domain)
	}
	return result, latency, nil
}
