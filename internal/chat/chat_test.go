package chat

import "testing"

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"plain ሰላም 👩‍💻\nline":        "plain ሰላም 👩‍💻\nline",
		"\x1b[2Jgone":                "gone",
		"\x1b]52;c;ZXZpbA==\x07clip": "clip",
		"a\rb\x00c\u009bd":           "abcd",
		"x‮evil⁩":                    "xevil",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}
