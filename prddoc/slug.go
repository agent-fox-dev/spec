package prddoc

import "strings"

// maxSlug is the most bytes a slug keeps: an id is typed and read, and a
// long title would make a long one.
const maxSlug = 40

// slugWords is how many words of a text make the slug of a piece that has
// no title: enough to tell two pieces apart, few enough to type.
const slugWords = 5

// slug is the id a title gives, or where there is no title the first
// slugWords words of text: in lower case, every run of characters other
// than a to z and 0 to 9 as one -, none at either end, cut to maxSlug bytes.
// One that starts with a digit gets the prefix item-, and an empty one is
// item, since an id starts with a letter.
func slug(title, text string) string {
	if title == "" {
		words := strings.Fields(text)
		title = strings.Join(words[:min(slugWords, len(words))], " ")
	}
	var b strings.Builder
	gap := false
	for _, c := range []byte(strings.ToLower(title)) {
		if c < '0' || c > '9' && c < 'a' || c > 'z' {
			gap = true
			continue
		}
		if gap && b.Len() > 0 {
			b.WriteByte('-')
		}
		gap = false
		b.WriteByte(c)
	}
	s := b.String()
	if len(s) > maxSlug {
		s = strings.TrimRight(s[:maxSlug], "-")
	}
	switch {
	case s == "":
		return "item"
	case s[0] >= '0' && s[0] <= '9':
		return "item-" + s
	}
	return s
}
