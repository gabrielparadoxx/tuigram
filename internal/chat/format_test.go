package chat

import (
	"strings"
	"testing"
)

func TestMarkdown(t *testing.T) {
	show := func(s string) string {
		text, ents := ParseMarkdown(s)
		out := text
		for _, e := range ents {
			out += "|" + string("bius`p%>lm#"[e.Style]) + text[e.From:e.To] + e.URL + e.Lang
		}
		return out
	}
	for in, want := range map[string]string{
		"plain":                   "plain",
		"a **bold** word":         "a bold word|bbold",
		"**b __both__**":          "b both|bb both|iboth",
		"~~no~~ ||psst||":         "no psst|sno|%psst",
		"`a ** b`":                "a ** b|`a ** b",
		"```go\nx := 1\n```":      "x := 1|px := 1go",
		"[site](example.com) x":   "site x|lsitehttps://example.com",
		"[bad](javascript:alert)": "[bad](javascript:alert)",
		"2**3**4 and a ** b ** c": "2**3**4 and a ** b ** c",
		"https://x.org/a__b__c":   "https://x.org/a__b__c",
		`not \**bold** here`:      "not **bold** here",
		`¯\_(ツ)_/¯`:               `¯\_(ツ)_/¯`,
		"**open":                  "**open",
		"****":                    "****",
		"ሰላም **ሰላም** 🙌":           "ሰላም ሰላም 🙌|bሰላም",
	} {
		if got := show(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestMarkdownRoundTrip(t *testing.T) {
	for _, s := range []string{"a **bold** [link](https://x.org/) and `co**de`", "**b __both__**", "```go\nx\n```", `literal \** and \__x`, "||a|| b", "[Hana](tg://user?id=5) hi", `\[a](https://x.org)`} {
		text, ents := ParseMarkdown(s)
		again, ents2 := ParseMarkdown(ToMarkdown(text, ents))
		if again != text || len(ents) != len(ents2) {
			t.Errorf("%q became %q: %v, %v", s, ToMarkdown(text, ents), ents, ents2)
			continue
		}
		for i := range ents {
			if ents[i] != ents2[i] {
				t.Errorf("%q: %v, %v", s, ents[i], ents2[i])
			}
		}
	}
}

func TestSpoilersStayHidden(t *testing.T) {
	text, ents := ParseMarkdown("the killer is ||ዮናስ|| ok")
	if s := (Message{Text: text, Entities: ents}).Summary(); strings.Contains(s, "ዮናስ") || s != "the killer is ░░░ ok" {
		t.Error(s)
	}
}

func FuzzMarkdown(f *testing.F) {
	f.Add("**a `b` [c](d.e)** \\** ||")
	f.Fuzz(func(t *testing.T, s string) {
		text, ents := ParseMarkdown(s)
		for _, e := range ents {
			if e.From < 0 || e.To > len(text) || e.From >= e.To {
				t.Fatalf("%q: %+v", s, e)
			}
		}
		ToMarkdown(text, ents)
		hideSpoilers(text, ents)
	})
}

func TestLanguageOfABlock(t *testing.T) {
	for s, want := range map[string][2]string{
		"```py print(\"code\")```":        {"py", `print("code")`},
		"```py\nif x:\n    print(x)\n```": {"py", "if x:\n    print(x)"},
		"```go build```":                  {"", "go build"},
		"```\npy print(1)\n```":           {"", "py print(1)"},
		"```py```":                        {"", "py"},
	} {
		text, ents := ParseMarkdown(s)
		if len(ents) != 1 || ents[0].Style != Pre || ents[0].Lang != want[0] || text != want[1] {
			t.Errorf("%q: %q %+v", s, text, ents)
		}
	}
}
