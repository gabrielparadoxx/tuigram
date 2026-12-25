package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

type fakePerson struct {
	said     []string
	password error
}

func (f *fakePerson) Ask(context.Context, string) (string, error) { return "", nil }
func (f *fakePerson) AskSecret(context.Context, string) (string, error) {
	return "", f.password
}
func (f *fakePerson) Say(s string) { f.said = append(f.said, s) }

func TestLoginWithQRCode(t *testing.T) {
	stop := errors.New("asked for the password")
	for _, twoSteps := range []bool{false, true} {
		asked := 0
		c := client(func(req bin.Encoder) (bin.Encoder, error) {
			r, ok := req.(*tg.AuthExportLoginTokenRequest)
			if !ok || r.APIID != 1 || r.APIHash != "x" {
				return nil, fmt.Errorf("unexpected %v", req)
			}
			asked++
			switch {
			case asked == 1:
				return &tg.AuthLoginToken{Token: []byte("a token"), Expires: int(time.Now().Add(time.Minute).Unix())}, nil
			case twoSteps:
				return nil, tgerr.New(401, "SESSION_PASSWORD_NEEDED")
			}
			return &tg.AuthLoginTokenSuccess{Authorization: &tg.AuthAuthorization{User: &tg.User{ID: 1}}}, nil
		})
		// It arrives before c.gaps runs, which would drop it.
		time.AfterFunc(50*time.Millisecond, func() {
			c.noticeScan(&tg.UpdateShort{Update: &tg.UpdateLoginToken{}})
		})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		p := &fakePerson{password: stop}
		err := c.loginQR(ctx, p)
		cancel()
		if twoSteps && !errors.Is(err, stop) || !twoSteps && err != nil {
			t.Error(twoSteps, err)
		}
		if len(p.said) != 2 || asked != 2 {
			t.Errorf("%d %q", asked, p.said)
		}
	}
}

func TestQRCodeIsSquare(t *testing.T) {
	code, err := qrCode("tg://login?token=" + strings.Repeat("Ab1_", 12))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(code, "\n")
	width := strings.Count(rows[0], "▀")
	if len(rows) != (width+1)/2 || width > 60 {
		t.Error(len(rows), width)
	}
	for _, r := range rows {
		if strings.Count(r, "▀") != width || !strings.HasSuffix(r, "\x1b[0m") {
			t.Errorf("%q", r)
		}
	}
	// The corner squares start after the margin, which is one row of text.
	const black = "\x1b[38;5;16;48;5;16m▀"
	if strings.Contains(rows[0], ";16;") || !strings.HasPrefix(rows[1], strings.Repeat("\x1b[38;5;231;48;5;231m▀", 2)+black) {
		t.Errorf("%q", rows[1])
	}
}
