package upstream

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var allowedSchemes = map[string]bool{
	"https": true, "h3": true, "tls": true, "quic": true,
	"tcp": true, "udp": true, "sdns": true,
}

type TestResult struct {
	Address  string
	Latency  time.Duration
	Protocol string
}

func Normalize(value string) string {
	value = strings.TrimSpace(value)
	if ip := net.ParseIP(value); ip != nil {
		if ip.To4() != nil {
			return net.JoinHostPort(value, "53")
		}
		return net.JoinHostPort(value, "53")
	}
	return value
}

func Validate(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("上游地址不能为空")
	}
	if strings.ContainsAny(value, "\r\n\t `'$;&|<>") {
		return errors.New("上游地址包含不允许的字符")
	}
	if strings.Contains(value, "://") {
		u, err := url.Parse(value)
		if err != nil || !allowedSchemes[strings.ToLower(u.Scheme)] {
			return fmt.Errorf("不支持的上游协议: %s", value)
		}
		if u.Scheme == "sdns" {
			if u.Host == "" && u.Opaque == "" {
				return errors.New("DNS Stamp 不能为空")
			}
			return nil
		}
		if u.Hostname() == "" {
			return errors.New("上游主机名不能为空")
		}
		if port := u.Port(); port != "" {
			if err := validatePort(port); err != nil {
				return err
			}
		}
		if (u.Scheme == "tls" || u.Scheme == "quic" || u.Scheme == "tcp" || u.Scheme == "udp") && (u.Path != "" || u.RawQuery != "") {
			return fmt.Errorf("%s 上游不能包含路径或查询参数", u.Scheme)
		}
		return nil
	}
	if ip := net.ParseIP(value); ip != nil {
		return nil
	}
	host, port, err := net.SplitHostPort(value)
	if err != nil {
		return fmt.Errorf("普通 DNS 应使用 IP:端口、[IPv6]:端口或带协议地址: %w", err)
	}
	if net.ParseIP(host) == nil && (looksLikeIPv4(host) || !validHostname(host)) {
		return fmt.Errorf("无效主机名: %s", host)
	}
	return validatePort(port)
}

func looksLikeIPv4(host string) bool {
	if strings.Count(host, ".") != 3 {
		return false
	}
	for _, r := range host {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

func validatePort(value string) error {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("无效端口: %s", value)
	}
	return nil
}

func validHostname(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	return true
}

func Test(ctx context.Context, address string) (TestResult, error) {
	started := time.Now()
	if err := Validate(address); err != nil {
		return TestResult{}, err
	}
	if strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "h3://") {
		target := address
		if strings.HasPrefix(target, "h3://") {
			target = "https://" + strings.TrimPrefix(target, "h3://")
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
		resp, err := (&http.Client{Timeout: 6 * time.Second}).Do(req)
		if err != nil {
			return TestResult{}, err
		}
		_ = resp.Body.Close()
		return TestResult{Address: address, Latency: time.Since(started), Protocol: "https"}, nil
	}
	if strings.HasPrefix(address, "sdns://") {
		return TestResult{}, errors.New("DNS Stamp 需要通过 dnsproxy 执行实际健康检查")
	}
	hostport := address
	protocol := "udp"
	for _, prefix := range []string{"tls://", "quic://", "tcp://", "udp://"} {
		if strings.HasPrefix(hostport, prefix) {
			protocol = strings.TrimSuffix(prefix, "://")
			hostport = strings.TrimPrefix(hostport, prefix)
		}
	}
	if protocol == "tls" {
		if _, _, err := net.SplitHostPort(hostport); err != nil {
			hostport = net.JoinHostPort(hostport, "853")
		}
	} else if _, _, err := net.SplitHostPort(hostport); err != nil {
		hostport = net.JoinHostPort(hostport, "53")
	}
	if protocol == "quic" {
		return TestResult{}, errors.New("该协议需要通过实际 DNS 查询进行健康检查")
	}
	d := net.Dialer{Timeout: 4 * time.Second}
	resolver := &net.Resolver{PreferGo: true}
	resolver.Dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		if protocol == "tls" {
			host, _, _ := net.SplitHostPort(hostport)
			tlsDialer := tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
			return tlsDialer.DialContext(ctx, "tcp", hostport)
		}
		return d.DialContext(ctx, protocol, hostport)
	}
	if _, err := resolver.LookupHost(ctx, "www.google.com"); err != nil {
		return TestResult{}, err
	}
	return TestResult{Address: address, Latency: time.Since(started), Protocol: protocol}, nil
}
