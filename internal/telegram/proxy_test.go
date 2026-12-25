package telegram

import (
	"context"
	"encoding/base64"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/telegram/dcs"
)

func TestParseProxy(t *testing.T) {
	plain, tls := "dd"+strings.Repeat("ab", 16), "ee"+strings.Repeat("ab", 16)+"676f6f676c652e636f6d"
	in64 := base64.URLEncoding.EncodeToString(append([]byte{0xee}, []byte(strings.Repeat("\xfb", 16)+"google.com")...))
	for _, s := range []string{"socks5://localhost:9050", "socks5://me:p%40ss@[::1]:1080", " tg://socks?server=example.com&port=1080&user=a&pass=b ",
		"https://t.me/socks?server=example.com&port=1080", "tg://proxy?server=example.com&port=443&secret=" + plain,
		"https://t.me/proxy?server=example.com&port=443&secret=" + tls, "https://t.me/proxy?server=example.com&port=443&secret=" + in64,
		"https://t.me/proxy?server=example.com&port=443&secret=" + strings.TrimRight(in64, "=")} {
		if route, err := ParseProxy(s); err != nil || route == nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	for _, s := range []string{"localhost:9050", "http://localhost:8080", "socks5://localhost", "socks5://:1080", "socks5://h:99999", "socks5://h:1/x",
		"socks5://me:hunter2@h:port", "socks5://me:hunter2@h:1/%zz", "https://example.com/proxy?server=a&port=1&secret=" + plain,
		"tg://proxy?server=example.com&port=443", "tg://proxy?server=example.com&port=443&secret=abcd", "tg://join?server=a&port=1"} {
		route, err := ParseProxy(s)
		if err == nil || route != nil {
			t.Errorf("%s should be refused", s)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("shows the password: %v", err)
		}
	}
	if route, err := ParseProxy(""); route != nil || err != nil {
		t.Error("nothing should mean the direct way", route, err)
	}
}

// TestGoesThroughTheProxy plays a SOCKS5 server which wants a password.
func TestGoesThroughTheProxy(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	asked := make(chan string, 20)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				b := make([]byte, 300)
				read := func(n int) []byte { io.ReadFull(c, b[:n]); return b[:n] }
				read(int(read(2)[1])) // the ways to log in
				c.Write([]byte{5, 2})
				name := string(read(int(read(2)[1])))
				password := string(read(int(read(1)[0])))
				c.Write([]byte{1, 0})
				n := map[byte]int{1: 4, 4: 16}[read(4)[3]] // IPv4 or IPv6
				asked <- name + ":" + password + " " + net.IP(read(n)).String()
				read(2)
				c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				io.Copy(io.Discard, c)
			}()
		}
	}()
	route, err := ParseProxy("socks5://me:secret@" + l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := route.Primary(ctx, 2, dcs.Prod())
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if got := <-asked; !strings.HasPrefix(got, "me:secret 149.154.") && !strings.HasPrefix(got, "me:secret 2001:") {
		t.Error(got)
	}
	l.Close()
	if conn, err := route.Primary(ctx, 2, dcs.Prod()); err == nil {
		conn.Close()
		t.Error("went around a proxy which is down")
	}
}
