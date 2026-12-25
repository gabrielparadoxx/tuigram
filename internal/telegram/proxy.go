package telegram

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram/dcs"
	"golang.org/x/net/proxy"
)

// Route is a way to Telegram's servers. Nil is the direct one.
type Route = dcs.Resolver

// ParseProxy reads the address of a proxy: socks5://name:password@host:port, or
// a link as Telegram's apps share them, for SOCKS5 and for MTProto. Its errors
// don't repeat the address, which may have a password.
func ParseProxy(s string) (Route, error) {
	if s = strings.TrimSpace(s); s == "" {
		return nil, nil
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil, errors.New("the address can't be read")
	}
	kind := ""
	switch u.Scheme {
	case "socks5", "socks5h":
		if u.Path != "" && u.Path != "/" || u.RawQuery != "" {
			return nil, errors.New("it should end after the port")
		}
		password, _ := u.User.Password()
		return socks(u.Hostname(), u.Port(), u.User.Username(), password)
	case "tg":
		kind = u.Host
	case "https", "http":
		if host := strings.ToLower(u.Host); host == "t.me" || host == "telegram.me" {
			kind = strings.Trim(u.Path, "/")
		}
	}
	q := u.Query()
	switch kind {
	case "socks":
		return socks(q.Get("server"), q.Get("port"), q.Get("user"), q.Get("pass"))
	case "proxy":
		addr, err := address(q.Get("server"), q.Get("port"))
		if err != nil {
			return nil, err
		}
		secret, err := proxySecret(q.Get("secret"))
		if err != nil {
			return nil, err
		}
		route, err := dcs.MTProxy(addr, secret, dcs.MTProxyOptions{})
		if err != nil {
			return nil, errors.New("the secret isn't one of an MTProto proxy")
		}
		return route, nil
	}
	return nil, errors.New("it should start with socks5://, or be a t.me/proxy or t.me/socks link")
}

func address(host, port string) (string, error) {
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || host == "" {
		return "", errors.New("it needs a server and a port")
	}
	return net.JoinHostPort(host, port), nil
}

func socks(host, port, user, password string) (Route, error) {
	addr, err := address(host, port)
	if err != nil {
		return nil, err
	}
	var auth *proxy.Auth
	if user != "" {
		auth = &proxy.Auth{User: user, Password: password}
	}
	d, err := proxy.SOCKS5("tcp", addr, auth, &net.Dialer{})
	if err != nil {
		return nil, fmt.Errorf("setting up the proxy: %w", err)
	}
	dial, ok := d.(proxy.ContextDialer)
	if !ok {
		return nil, errors.New("this kind of proxy isn't supported")
	}
	return dcs.Plain(dcs.PlainOptions{Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return dial.DialContext(ctx, network, addr)
	}}), nil
}

// proxySecret reads both ways to write it: in hex, or in one of the kinds of base64.
func proxySecret(s string) ([]byte, error) {
	if b, err := hex.DecodeString(s); err == nil && len(b) > 0 {
		return b, nil
	}
	s = strings.NewReplacer("+", "-", " ", "-", "/", "_").Replace(strings.TrimRight(s, "="))
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) == 0 {
		return nil, errors.New("the secret can't be read")
	}
	return b, nil
}
