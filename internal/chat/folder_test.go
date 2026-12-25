package chat

import "testing"

func TestFolderHas(t *testing.T) {
	f := Folder{Contacts: true, Groups: true, NoMuted: true, NoRead: true, NoArchived: true, Pinned: []int64{1}, Include: []int64{2}, Exclude: []int64{3}}
	for _, x := range []struct {
		c    Chat
		want bool
	}{
		{Chat{ID: 1, Muted: true, Archived: true}, true}, {Chat{ID: 2, Kind: Channel}, true},
		{Chat{ID: 3, Contact: true, Unread: 1}, false}, {Chat{ID: 4, Contact: true, Unread: 1}, true},
		{Chat{ID: 4, Contact: true}, false}, {Chat{ID: 4, Unread: 1}, false}, {Chat{ID: 4, Self: true, Unread: 1}, true},
		{Chat{ID: 5, Kind: Group, Unread: 1}, true}, {Chat{ID: 5, Kind: Group, Unread: 1, Muted: true}, false},
		{Chat{ID: 5, Kind: Group, Unread: 1, Archived: true}, false}, {Chat{ID: 6, Kind: Bot, Unread: 1}, false},
	} {
		if f.Has(&x.c) != x.want {
			t.Errorf("%+v: want %v", x.c, x.want)
		}
	}
}
