package telegram

import (
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tuigram/internal/chat"
)

func TestCalls(t *testing.T) {
	declined, answered := 0, false
	c := client(func(req bin.Encoder) (bin.Encoder, error) {
		r, ok := req.(*tg.PhoneDiscardCallRequest)
		if !ok || r.Peer != (tg.InputPhoneCall{ID: 70, AccessHash: 77}) {
			t.Errorf("%T %+v", req, req)
		}
		if answered {
			return nil, tgerr.New(400, "CALL_ALREADY_ACCEPTED")
		}
		declined++
		return &tg.Updates{}, nil
	})
	users := tg.EntitiesFrom([]tg.UserClass{&tg.User{ID: 5, AccessHash: 55, FirstName: "Meron", Phone: "251900000000", Username: "meron"}}, nil)
	ring := func(id, from int64, at time.Time) {
		c.phoneCall(t.Context(), users, &tg.PhoneCallRequested{ID: id, AccessHash: 77, AdminID: from, ParticipantID: 1, Date: int(at.Unix())})
	}
	ring(70, 5, time.Now())
	e, ok := (<-c.events).(chat.Call)
	if !ok || e.ID != 70 || e.From.Name != "Meron" || e.From.Phone != "+251900000000" || e.From.Username != "meron" {
		t.Fatalf("%+v", e)
	}
	answered = true
	if c.Decline(t.Context(), 70) == nil {
		t.Error("no word that it was answered")
	}
	answered = false
	if err := c.Decline(t.Context(), 70); err != nil || declined != 1 {
		t.Error(declined, err)
	}
	if err := c.Decline(t.Context(), 70); err != nil || declined != 1 {
		t.Error("it's already over", declined, err)
	}

	ring(71, 5, time.Now())
	<-c.events
	c.phoneCall(t.Context(), users, &tg.PhoneCallDiscarded{ID: 71})
	if e := <-c.events; e != (chat.CallEnded{ID: 71}) {
		t.Errorf("%+v", e)
	}
	ring(72, 1, time.Now())                 // our own
	ring(73, 5, time.Now().Add(-time.Hour)) // long over
	c.phoneCall(t.Context(), users, &tg.PhoneCallDiscarded{ID: 74})
	if len(c.events) != 0 {
		t.Errorf("%+v", <-c.events)
	}
}
