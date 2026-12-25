package ui

// icons are drawn in the theme's colors. They come from Nerd Fonts, which kitty
// and other modern terminals include. They are one cell wide, but many fonts
// draw them wider, so a space has to follow.
var icons = struct {
	attach, smile, mic, send, menu, edit, cancel, sticker, gif, packs, search string
	play, pause, back, forward, volume, settings, more, comment               string
	previous, next, lock                                                      string
}{"", "", "", "", "", "", "", "", "", "", "",
	"\uf04b", "\uf04c", "\uf04a", "\uf04e", "\uf028", "\uf013", "\uf141", "\uf075",
	"\uf048", "\uf051", "\uf023"}

// PlainIcons switches to characters every font has.
func PlainIcons() {
	icons.attach, icons.smile, icons.mic, icons.send, icons.menu, icons.edit = "+", "☺", "●", "➤", "☰", "✎"
	icons.cancel, icons.sticker, icons.gif, icons.packs, icons.search = "✕", "▣", "▶", "≡", "/"
	icons.play, icons.pause, icons.back, icons.forward, icons.volume, icons.settings, icons.more = "▶", "‖", "«", "»", "♪", "⚙", "⋯"
	icons.comment, icons.previous, icons.next, icons.lock = "›", "⇤", "⇥", "◈"
}
