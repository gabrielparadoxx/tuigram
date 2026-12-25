package telegram

import (
	"unicode/utf16"

	"github.com/gotd/td/tg"

	"tuigram/internal/chat"
)

// formatted cleans a text and translates its formatting. Cleaning changes the
// text, and Telegram counts in UTF-16, so it goes piece by piece.
func formatted(s string, raw []tg.MessageEntityClass) (string, []chat.Entity) {
	u := utf16.Encode([]rune(s))
	cuts := make([]bool, len(u)+1)
	for _, e := range raw {
		if from, to := e.GetOffset(), e.GetOffset()+e.GetLength(); from >= 0 && from < to && to <= len(u) {
			cuts[from], cuts[to] = true, true
		}
	}
	at := make([]int, len(u)+1) // the place in the clean text
	out, start := "", 0
	for i := range cuts {
		if cuts[i] || i == len(u) {
			out += chat.CleanText(string(utf16.Decode(u[start:i])))
			at[i], start = len(out), i
		}
	}
	var ents []chat.Entity
	for _, raw := range raw {
		from, to := raw.GetOffset(), raw.GetOffset()+raw.GetLength()
		if from < 0 || from >= to || to > len(u) || at[from] >= at[to] {
			continue
		}
		e := chat.Entity{From: at[from], To: at[to]}
		text := out[e.From:e.To]
		switch x := raw.(type) {
		case *tg.MessageEntityBold:
			e.Style = chat.Bold
		case *tg.MessageEntityItalic:
			e.Style = chat.Italic
		case *tg.MessageEntityUnderline:
			e.Style = chat.Underline
		case *tg.MessageEntityStrike:
			e.Style = chat.Strike
		case *tg.MessageEntityCode:
			e.Style = chat.Code
		case *tg.MessageEntityPre:
			e.Style, e.Lang = chat.Pre, chat.CleanLine(x.Language)
		case *tg.MessageEntitySpoiler:
			e.Style = chat.Spoiler
		case *tg.MessageEntityBlockquote:
			e.Style = chat.Quote
		case *tg.MessageEntityURL:
			if e.Style, e.URL = chat.Link, chat.WebAddress(text); e.URL == "" {
				continue
			}
		case *tg.MessageEntityTextURL:
			if e.Style, e.URL = chat.Link, chat.WebAddress(x.URL); e.URL == "" {
				continue
			}
		case *tg.MessageEntityMention:
			e.Style = chat.Mention
		case *tg.MessageEntityMentionName:
			e.Style, e.User = chat.Mention, x.UserID
		case *tg.MessageEntityHashtag, *tg.MessageEntityCashtag, *tg.MessageEntityBotCommand:
			e.Style = chat.Tag
		case *tg.MessageEntityCustomEmoji:
			e.Style, e.User = chat.Custom, x.DocumentID
		default:
			continue
		}
		ents = append(ents, e)
	}
	return out, ents
}

// entities is the way back, for what we send. Links without a hidden address,
// mentions and tags are found by the server.
func (c *Client) entities(text string, ents []chat.Entity) []tg.MessageEntityClass {
	units := func(s string) int { return len(utf16.Encode([]rune(s))) }
	var out []tg.MessageEntityClass
	for _, e := range ents {
		if e.From < 0 || e.From >= e.To || e.To > len(text) {
			continue
		}
		at, n := units(text[:e.From]), units(text[e.From:e.To])
		switch e.Style {
		case chat.Bold:
			out = append(out, &tg.MessageEntityBold{Offset: at, Length: n})
		case chat.Italic:
			out = append(out, &tg.MessageEntityItalic{Offset: at, Length: n})
		case chat.Underline:
			out = append(out, &tg.MessageEntityUnderline{Offset: at, Length: n})
		case chat.Strike:
			out = append(out, &tg.MessageEntityStrike{Offset: at, Length: n})
		case chat.Code:
			out = append(out, &tg.MessageEntityCode{Offset: at, Length: n})
		case chat.Pre:
			out = append(out, &tg.MessageEntityPre{Offset: at, Length: n, Language: e.Lang})
		case chat.Spoiler:
			out = append(out, &tg.MessageEntitySpoiler{Offset: at, Length: n})
		case chat.Quote:
			out = append(out, &tg.MessageEntityBlockquote{Offset: at, Length: n})
		case chat.Link:
			out = append(out, &tg.MessageEntityTextURL{Offset: at, Length: n, URL: e.URL})
		case chat.Custom:
			out = append(out, &tg.MessageEntityCustomEmoji{Offset: at, Length: n, DocumentID: e.User})
		case chat.Mention:
			if e.User == 0 {
				continue
			}
			if who, err := c.inputUser(e.User); err == nil {
				out = append(out, &tg.InputMessageEntityMentionName{Offset: at, Length: n, UserID: who})
			}
		}
	}
	return out
}
