package chat

import "testing"

func TestWhatAMessageShares(t *testing.T) {
	for name, c := range map[string]struct {
		m    Message
		want []SharedKind
	}{
		"photo":         {Message{File: &File{Kind: Photo}}, []SharedKind{Photos}},
		"video":         {Message{File: &File{Kind: Video}}, []SharedKind{Videos}},
		"GIF":           {Message{File: &File{Kind: Video, Motion: "mp4"}}, []SharedKind{GIFs}},
		"file":          {Message{File: &File{Kind: Document}}, []SharedKind{Files}},
		"music":         {Message{File: &File{Kind: Audio}}, []SharedKind{Music}},
		"voice":         {Message{File: &File{Kind: Voice}}, []SharedKind{Voices}},
		"video message": {Message{File: &File{Kind: Video, Round: true}}, []SharedKind{Voices}},
		"sticker":       {Message{File: &File{Kind: Sticker, Motion: "webm"}}, nil},
		"link":          {Message{Entities: []Entity{{Style: Link, URL: "https://example.com"}}}, []SharedKind{Links}},
		"photo, link":   {Message{File: &File{Kind: Photo}, Web: &WebPage{}}, []SharedKind{Photos, Links}},
		"text":          {Message{Text: "hi"}, nil},
	} {
		var got []SharedKind
		for k := Photos; int(k) < SharedKinds; k++ {
			if c.m.Shares(k) {
				got = append(got, k)
			}
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: %v, want %v", name, got, c.want)
			}
		}
	}
}
