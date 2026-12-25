package telegram

import (
	"context"
	"errors"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
)

// phoneCall tells about a call which comes in, and when it stops ringing. We
// can't talk, so any other news about it means that another device took over.
func (c *Client) phoneCall(ctx context.Context, e tg.Entities, raw tg.PhoneCallClass) error {
	c.remember(e)
	r, ok := raw.(*tg.PhoneCallRequested)
	if !ok {
		c.mu.Lock()
		_, known := c.calls[raw.GetID()]
		delete(c.calls, raw.GetID())
		c.mu.Unlock()
		if !known {
			return nil // one we make on another device
		}
		return c.emit(ctx, chat.CallEnded{ID: raw.GetID()})
	}
	if r.AdminID == c.selfID || time.Since(time.Unix(int64(r.Date), 0)) > chat.RingTime {
		return nil
	}
	c.mu.Lock()
	c.calls[r.ID] = r.AccessHash
	c.mu.Unlock()
	p, _ := c.peer(r.AdminID)
	from := chat.Profile{ID: r.AdminID, Name: c.name(r.AdminID), PhotoID: p.photo, Username: p.username}
	if u := e.Users[r.AdminID]; u != nil && u.Phone != "" {
		from.Phone = "+" + chat.CleanLine(u.Phone)
	}
	return c.emit(ctx, chat.Call{ID: r.ID, From: from, Video: r.Video})
}

// Decline ends a call which comes in, on all devices.
func (c *Client) Decline(ctx context.Context, callID int64) error {
	c.mu.Lock()
	hash, ok := c.calls[callID]
	c.mu.Unlock()
	if !ok {
		return nil // it's over
	}
	res, err := c.api.PhoneDiscardCall(ctx, &tg.PhoneDiscardCallRequest{
		Peer: tg.InputPhoneCall{ID: callID, AccessHash: hash}, Reason: &tg.PhoneCallDiscardReasonBusy{}})
	switch {
	case tgerr.Is(err, "CALL_ALREADY_DECLINED"):
	case tgerr.Is(err, "CALL_ALREADY_ACCEPTED"):
		return errors.New("it was already answered")
	case err != nil:
		return friendly(err)
	default:
		c.list(res)
	}
	c.mu.Lock()
	delete(c.calls, callID)
	c.mu.Unlock()
	return nil
}
