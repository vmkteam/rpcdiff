package diff

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestList(t *testing.T) {
	names := []string{"a", "b", "c", "d"}

	assert.Equal(t, "a, b, c, d", list(names, 4))
	assert.Equal(t, "a, b, c, d", list(names, 3), "one more name instead of the words about it")
	assert.Equal(t, "a, b and 2 more", list(names, 2))
}

// A release with hundreds of changes is still a short message.
func TestTextIsShort(t *testing.T) {
	changes := make([]Change, 0, 900)

	for i := range 300 {
		n := strconv.Itoa(i)
		changes = append(changes,
			Change{Level: NonBreaking, Action: Added, Object: ObjectModel, Model: "Model" + n},
			Change{Level: NonBreaking, Action: Added, Object: ObjectError, Method: "books.Method" + n, Name: "429", New: "too many requests"},
			Change{Level: NonBreaking, Action: Changed, Object: ObjectField, Model: "Book", Name: "field" + n, Attr: AttrDescription, Old: "", New: n},
		)
	}

	want := `New schema has non-breaking changes: 900 non-breaking

Non-breaking changes:
- error 429 added "too many requests": books.Method0, books.Method1, books.Method10, books.Method100, books.Method101, books.Method102, books.Method103, books.Method104, books.Method105, books.Method106 and 290 more
- added models: Model0, Model1, Model10, Model100, Model101, Model102, Model103, Model104, Model105, Model106 and 290 more
- changed descriptions: Book.field0, Book.field1, Book.field10, Book.field100, Book.field101, Book.field102, Book.field103, Book.field104, Book.field105, Book.field106 and 290 more
`
	assert.Equal(t, want, newReport(changes).Text())
}

// One long value or a long enum does not make the message long.
func TestTextCutsValues(t *testing.T) {
	enum := func(prefix string) []any {
		values := make([]any, 0, 200)
		for i := range 200 {
			values = append(values, prefix+strconv.Itoa(i))
		}

		return values
	}

	long := strings.Repeat("é", 5000)
	at := Change{Level: Breaking, Action: Changed, Object: ObjectParam, Method: "books.List", Name: "genre"}

	byDefault, byEnum := at, at
	byDefault.Attr, byDefault.Old, byDefault.New = "default", long, map[string]any{"text": long}
	byEnum.Attr, byEnum.Old, byEnum.New = AttrEnum, enum("a"), enum("b")

	want := `New schema has breaking changes: 2 breaking

Breaking changes:
- books.List: arg genre: default "` + long[:2*maxValue] + `…" → {"text":"` + long[:2*(maxValue-9)] + `…, added values "b0", "b1", "b2", "b3", "b4", "b5", "b6", "b7", "b8", "b9" and 190 more, removed values "a0", "a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9" and 190 more
`
	assert.Equal(t, want, newReport([]Change{byDefault, byEnum}).Text())
}

func TestTextOfFacts(t *testing.T) {
	const (
		book = `"Book":{"type":"object","properties":{"id":{"type":"integer"}}}`
		oldM = `{"name":"a.Get","params":[{"name":"x","description":"Old"}],"result":null},
			{"name":"b.Get","deprecated":true,"result":{"schema":{"$ref":"#/components/schemas/Book"}}},
			{"name":"c.Get","params":[{"name":"x","schema":{"type":"string"}},{"name":"y","schema":{"type":"string","enum":["a"]}}]}`
		newM = `{"name":"a.Get","params":[{"name":"x","description":"New"}],"result":{"schema":{"$ref":"#/components/schemas/Book"}}},
			{"name":"b.Get","result":null},
			{"name":"c.Get","deprecated":true,"params":[{"name":"x","deprecated":true,"schema":{"type":"string","maxLength":10}},{"name":"y","schema":{"type":"string"}}]}`
	)

	want := `New schema has breaking changes: 1 breaking, 7 non-breaking

Breaking changes:
- b.Get: removed response: Book

Non-breaking changes:
- a.Get: added response: Book
- b.Get: not deprecated anymore: method
- c.Get
    now deprecated: method, arg x
    arg x: maxLength none → 10
    arg y: values ["a"] → none
- changed description: a.Get(x)
`
	assert.Equal(t, want, compareJSON(t, api(oldM, book), api(newM, book)).Text())
}
