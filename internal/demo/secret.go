package demo

import (
	"context"
	"crypto/sha512"
	"fmt"
	"slices"
	"time"

	"tuigram/internal/chat"
)

// Nothing is encrypted here: these chats only look like secret ones.

const saron = 14

var secretChat = chat.SecretID(5)

func (b *Backend) secret(id int64, f func(*chat.Chat)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := b.index(id)
	if i < 0 || b.chats[i].Secret == nil {
		return fmt.Errorf("this secret chat has ended")
	}
	s := *b.chats[i].Secret // the interface has the old one
	b.chats[i].Secret = &s
	f(&b.chats[i])
	b.chats[i].CanSend = s.State == chat.SecretReady
	return nil
}

func (b *Backend) note(id int64, text string) {
	b.events <- chat.NewMessage{Message: b.add(chat.Message{ChatID: id, Service: true, Text: text})}
	b.events <- chat.ChatsChanged{}
}

func (b *Backend) newSecret(user int64, state chat.SecretState) chat.Chat {
	name := b.name(user)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	c := chat.Chat{ID: chat.SecretID(b.nextID), Name: name, Last: time.Now(), Preview: "Waiting for them to accept the secret chat on their phone", Secret: &chat.Secret{User: user, State: state}}
	if i := b.index(user); i >= 0 {
		c.PhotoID = b.chats[i].PhotoID
	}
	b.chats = append(b.chats, c)
	return c
}

func (b *Backend) StartSecret(_ context.Context, user int64) (chat.Chat, error) {
	c := b.newSecret(user, chat.SecretWaiting)
	b.add(chat.Message{ChatID: c.ID, Service: true, Text: "Waiting for them to accept the secret chat on their phone"})
	if b.Reply {
		go func() {
			time.Sleep(3 * time.Second)
			b.AcceptSecret(context.Background(), c.ID)
		}()
	}
	return c, nil
}

// AskForSecret makes someone else ask us.
func (b *Backend) AskForSecret(user int64) chat.Chat {
	c := b.newSecret(user, chat.SecretAsked)
	b.secret(c.ID, func(c *chat.Chat) { c.Preview = c.Name + " wants to start a secret chat" })
	b.note(c.ID, c.Name+" wants to start a secret chat")
	return c
}

func (b *Backend) AcceptSecret(_ context.Context, id int64) error {
	err := b.secret(id, func(c *chat.Chat) { c.Secret.State = chat.SecretReady })
	if err == nil {
		go b.note(id, "Only you two can read this chat. To be sure, compare the key")
	}
	return err
}

func (b *Backend) EndSecret(ctx context.Context, id int64) error {
	asked := false
	err := b.secret(id, func(c *chat.Chat) {
		asked = c.Secret.State == chat.SecretAsked
		c.Secret.State = chat.SecretEnded
	})
	if err == nil && asked {
		return b.DeleteChat(ctx, id, true)
	}
	if err == nil {
		go b.note(id, "This secret chat has ended")
	}
	return err
}

func (b *Backend) SetSecretTimer(_ context.Context, id int64, seconds int) error {
	err := b.secret(id, func(c *chat.Chat) { c.Secret.Timer = seconds })
	if err == nil {
		go b.note(id, fmt.Sprintf("You set the timer to %s", chat.Span(seconds)))
	}
	return err
}

func (b *Backend) SecretKey(_ context.Context, id int64) ([]byte, error) {
	sum := sha512.Sum512(fmt.Append(nil, id))
	return sum[:36], nil
}

// expire deletes a message like the timer of a secret chat does.
func (b *Backend) expire(id int64, msg, seconds int) {
	time.Sleep(time.Duration(seconds) * time.Second)
	b.mu.Lock()
	b.msgs[id] = slices.DeleteFunc(b.msgs[id], func(m chat.Message) bool { return m.ID == msg })
	b.mu.Unlock()
	b.events <- chat.Deleted{ChatID: id, IDs: []int{msg}}
}
