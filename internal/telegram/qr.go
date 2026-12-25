package telegram

import (
	"context"
	"fmt"
	"strings"

	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"rsc.io/qr"
)

// noticeScan looks for the news that our QR code was accepted. It comes before
// the login is done, when c.gaps doesn't pass anything on yet.
func (c *Client) noticeScan(u tg.UpdatesClass) {
	var list []tg.UpdateClass
	switch u := u.(type) {
	case *tg.UpdateShort:
		list = []tg.UpdateClass{u.Update}
	case *tg.Updates:
		list = u.Updates
	case *tg.UpdatesCombined:
		list = u.Updates
	}
	for _, x := range list {
		if _, ok := x.(*tg.UpdateLoginToken); ok {
			select {
			case c.scanned <- struct{}{}:
			default: // it knows already
			}
		}
	}
}

// loginQR shows a code to scan with a phone which is logged in. Telegram
// replaces it about twice a minute.
func (c *Client) loginQR(ctx context.Context, p Prompter) error {
	p.Say("On your phone, open Telegram, then Settings > Devices > Link Desktop Device, and scan this.\nIt logs in to your account, so don't show it to anyone. (ctrl+c to stop)")
	rows := 0
	login := qrlogin.NewQR(c.api, c.appID, c.appHash, qrlogin.Options{Migrate: c.td.MigrateTo})
	_, err := login.Auth(ctx, c.scanned, func(_ context.Context, t qrlogin.Token) error {
		code, err := qrCode(t.URL())
		if err != nil {
			return err
		}
		if rows > 0 { // over the last one
			code = fmt.Sprintf("\x1b[%dA", rows) + code
		}
		rows = strings.Count(code, "\n") + 1
		p.Say(code)
		return nil
	})
	switch {
	case err == nil:
		return nil
	case tgerr.Is(err, "SESSION_PASSWORD_NEEDED"):
		return c.password(ctx, p)
	case tgerr.Is(err, "API_ID_INVALID"):
		return errBadAPI
	}
	return fmt.Errorf("logging in with a QR code: %w", err)
}

// qrCode draws a code with two dots per character, black on white whatever the
// colors of the terminal are.
func qrCode(text string) (string, error) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return "", err
	}
	const margin = 2
	color := func(x, y int) int {
		if code.Black(x, y) { // false outside of it
			return 16
		}
		return 231
	}
	var rows []string
	for y := -margin; y < code.Size+margin; y += 2 {
		var b strings.Builder
		for x := -margin; x < code.Size+margin; x++ {
			fmt.Fprintf(&b, "\x1b[38;5;%d;48;5;%dm▀", color(x, y), color(x, y+1))
		}
		rows = append(rows, b.String()+"\x1b[0m")
	}
	return strings.Join(rows, "\n"), nil
}
