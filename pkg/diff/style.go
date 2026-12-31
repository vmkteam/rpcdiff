package diff

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// maxMarkdown is a limit of characters. Slack takes 12000 of them in Markdown blocks of
// a message and rejects a longer one, Mattermost takes 16383 in a post. The rest is for
// words that a script adds.
const maxMarkdown = 11000

// style is a way to write a report.
type style struct {
	nested  string                // start of a line that belongs to the previous one
	code    func(s string) string // writes a name or a value from a schema
	bold    func(s string) string
	heading func(level Level, text string) string
}

var plainText = style{
	nested:  "    ",
	code:    func(s string) string { return s },
	bold:    func(s string) string { return s },
	heading: func(_ Level, text string) string { return text + ":" },
}

var markdown = style{
	nested: "  - ",
	code:   codeSpan,
	bold:   func(s string) string { return "**" + s + "**" },
	heading: func(level Level, text string) string {
		return levelIcons[level] + " **" + text + "**\n" // a list needs an empty line before it
	},
}

var levelIcons = map[Level]string{
	None:        "",
	Breaking:    "🔴",
	Dangerous:   "🟠",
	NonBreaking: "🟢",
}

// Markdown returns the same report as Text for chats that render Markdown. It fits into one
// message: when it does not, lines at the end are left out, the worst changes go first.
func (r *Report) Markdown() string {
	return cutLines(r.render(markdown), maxMarkdown)
}

func (st style) codes(names []string) []string {
	result := make([]string, 0, len(names))
	for _, name := range names {
		result = append(result, st.code(name))
	}

	return result
}

// codeSpan keeps text from a schema as it is: chats do not look for markup and mentions there.
func codeSpan(s string) string {
	s = strings.Join(strings.Fields(s), " ") // a line break ends a list item

	if s == "" {
		s = `""`
	}

	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}

	if len(fence) > 1 {
		s = " " + s + " " // a backtick at the edge would be a part of the fence
	}

	return fence + s + fence
}

// cutLines drops lines at the end of a text that is longer than the limit.
func cutLines(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}

	const note = "\n…and %d more lines\n"

	size := len(note) + 10 // digits of the number
	lines := strings.SplitAfter(strings.TrimSuffix(s, "\n"), "\n")

	for i, line := range lines {
		size += utf8.RuneCountInString(line)
		if size > limit {
			return strings.Join(lines[:i], "") + fmt.Sprintf(note, len(lines)-i)
		}
	}

	return s
}
