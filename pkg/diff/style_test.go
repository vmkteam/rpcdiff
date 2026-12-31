package diff

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCodeSpan(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"name", "books.Get", "`books.Get`"},
		{"markup and mentions", "*a* @all <b>", "`*a* @all <b>`"},
		{"backtick inside", "a`b", "`` a`b ``"},
		{"backticks at the edges", "``a``", "``` ``a`` ```"},
		{"line break", "a\n- b", "`a - b`"},
		{"empty", "", "`\"\"`"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, codeSpan(tc.in))
		})
	}
}

// The first comparison may be with an empty schema, and every method is new then.
func TestMarkdownFitsIntoMessage(t *testing.T) {
	changes := func(count int) []Change {
		result := make([]Change, 0, 2*count)
		for i := range count {
			n := strconv.Itoa(i)
			result = append(result,
				Change{Level: Breaking, Action: Removed, Object: ObjectMethod, Method: "books.LongNameOfMethod" + n},
				Change{Level: NonBreaking, Action: Added, Object: ObjectField, Model: "Model" + n, Name: "field"},
			)
		}

		return result
	}

	t.Run("everything", func(t *testing.T) {
		got := newReport(changes(40)).Markdown()
		assert.NotContains(t, got, "more")
		assert.Contains(t, got, "- `Model39`: added optional field `field`\n")
	})

	t.Run("the worst changes", func(t *testing.T) {
		got := newReport(changes(5000)).Markdown()
		assert.LessOrEqual(t, utf8.RuneCountInString(got), maxMarkdown)
		assert.Contains(t, got, "**: 5000 breaking, 5000 non-breaking\n")
		assert.Contains(t, got, "`books.LongNameOfMethod0`")
		assert.Contains(t, got, " and 4950 more\n")

		var dropped int

		_, err := fmt.Sscanf(got[strings.LastIndex(got, "…"):], "…and %d more lines", &dropped)
		require.NoError(t, err)
		assert.Equal(t, 5000, dropped+strings.Count(got, "- `Model"))
	})
}
