package telegram

import (
	"context"
	"errors"
	"fmt"

	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// Prompter asks the person at the terminal for login details.
type Prompter interface {
	Ask(ctx context.Context, question string) (string, error)
	AskSecret(ctx context.Context, question string) (string, error)
	Say(text string)
}

const loginAttempts = 3

var (
	errBadAPI = errors.New("Telegram rejected the api_id or api_hash. Check yours at https://my.telegram.org, or update tuigram if you never entered any")
	// errSharedAPI can happen to packages, which have the same id for everyone.
	errSharedAPI = errors.New("Telegram has blocked this api_id, as too many share it. Update tuigram, or put your own api_id and api_hash from https://my.telegram.org in config.toml")
)

// apiProblem explains errors about the api_id, and is nil for all others.
func apiProblem(err error) error {
	switch {
	case tgerr.Is(err, "API_ID_INVALID"):
		return errBadAPI
	case tgerr.Is(err, "API_ID_PUBLISHED_FLOOD"):
		return errSharedAPI
	}
	return nil
}

func (c *Client) login(ctx context.Context, p Prompter) error {
	status, err := c.td.Auth().Status(ctx)
	if err != nil {
		return err
	}
	if status.Authorized {
		return nil
	}

	var phone string
	var res tg.AuthSentCodeClass
	for attempt := 1; ; attempt++ {
		phone, err = p.Ask(ctx, "Your full phone number, with country code (like +251912345678),\nor only enter to scan a QR code with your phone instead: ")
		if err != nil {
			return err
		}
		if phone == "" {
			return c.loginQR(ctx, p)
		}
		res, err = c.td.Auth().SendCode(ctx, phone, auth.SendCodeOptions{})
		if err == nil {
			break
		}
		switch {
		case apiProblem(err) != nil:
			return apiProblem(err)
		case tgerr.Is(err, "PHONE_NUMBER_INVALID") && attempt < loginAttempts:
			p.Say("Telegram doesn't recognise that number, try again.")
		default:
			return fmt.Errorf("requesting a login code: %w", err)
		}
	}
	if _, done := res.(*tg.AuthSentCodeSuccess); done {
		return nil
	}
	sent, ok := res.(*tg.AuthSentCode)
	if !ok {
		return fmt.Errorf("Telegram wants a login step this app doesn't support (%s)", res.TypeName())
	}
	if _, inApp := sent.Type.(*tg.AuthSentCodeTypeApp); inApp {
		p.Say("Telegram sent a code to your other devices: look for the chat named \"Telegram\".")
	} else {
		p.Say("Telegram sent you a login code.")
	}

	for attempt := 1; ; attempt++ {
		code, err := p.Ask(ctx, "Login code: ")
		if err != nil {
			return err
		}
		_, err = c.td.Auth().SignIn(ctx, phone, code, sent.PhoneCodeHash)
		var signUp *auth.SignUpRequired
		switch {
		case err == nil:
			return nil
		case errors.Is(err, auth.ErrPasswordAuthNeeded):
			return c.password(ctx, p)
		case errors.As(err, &signUp):
			return errors.New("there's no Telegram account with this number; create one in an official app first")
		case tgerr.Is(err, "PHONE_CODE_INVALID") && attempt < loginAttempts:
			p.Say("That code isn't right, try again.")
		default:
			return fmt.Errorf("signing in: %w", err)
		}
	}
}

func (c *Client) password(ctx context.Context, p Prompter) error {
	for attempt := 1; ; attempt++ {
		pw, err := p.AskSecret(ctx, "Two-step verification password: ")
		if err != nil {
			return err
		}
		_, err = c.td.Auth().Password(ctx, pw)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, auth.ErrPasswordInvalid) && attempt < loginAttempts:
			p.Say("That password isn't right, try again.")
		default:
			return fmt.Errorf("checking the password: %w", err)
		}
	}
}

// Logout ends the session on Telegram's side.
func (c *Client) Logout(ctx context.Context) error {
	return c.connect(ctx, func(ctx context.Context) error {
		status, err := c.td.Auth().Status(ctx)
		if err != nil || !status.Authorized {
			return err
		}
		_, err = c.api.AuthLogOut(ctx)
		return err
	})
}
