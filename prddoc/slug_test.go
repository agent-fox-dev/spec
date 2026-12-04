package prddoc

import (
	"regexp"
	"strings"
	"testing"
)

// A slug is the title, or the first five words of the text where there is
// no title, in lower case, each run of other characters than a to z and 0
// to 9 one hyphen, none at the ends, cut to 40 bytes without a closing
// hyphen; it starts with a letter, through the prefix item- where needed.
func TestSlug_MakesAnIDFromTheTitleOrTheFirstWordsOfTheText(t *testing.T) {
	id := regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	forty := strings.Repeat("a", 40)
	for _, tc := range []struct{ title, text, want string }{
		{"The checklist", "", "the-checklist"},
		{"`spec` takes a document", "", "spec-takes-a-document"},
		{"", "A person can do it from `afc` every day", "a-person-can-do-it"},
		{"", "  Two\nwords  ", "two-words"},
		{"A title", "and a text", "a-title"},
		{"42 is the answer", "", "item-42-is-the-answer"},
		{"É!", "", "item"},
		{"***", "", "item"},
		{"", "", "item"},
		{strings.Repeat("abcd", 20), "", strings.Repeat("abcd", 10)},
		{forty + "-more", "", forty},
		{forty[:39] + " more", "", forty[:39]},
	} {
		t.Run(tc.title+"|"+tc.text, func(t *testing.T) {
			got := slug(tc.title, tc.text)
			if got != tc.want {
				t.Errorf("slug(%q, %q) = %q; want %q", tc.title, tc.text, got, tc.want)
			}
			if !id.MatchString(got) || len(got) > 45 {
				t.Errorf("%q is not an id of at most 45 characters", got)
			}
		})
	}
}
