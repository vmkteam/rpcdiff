package diff

import (
	"testing"
	"unicode/utf8"
)

// Any input gives a report or an error, never a panic, and a schema does not differ from itself.
func FuzzCompare(f *testing.F) {
	oldJSON, newJSON := readFile(f, "old.json"), readFile(f, "new.json")
	f.Add([]byte(oldJSON), []byte(newJSON))
	f.Add([]byte(newJSON), []byte(oldJSON))
	f.Add([]byte(api(`{"name":"m","result":{"schema":{"$ref":"/A"}}}`, `"A":{"additionalProperties":{"$ref":"/A"}}`)), []byte(api(`{"name":"m","result":{"schema":{}}}`, "")))
	f.Add([]byte(api(`{"name":"m","params":[{"name":"x","schema":true}]}`, `"A":null,"B":{"$ref":"/B"}`)), []byte(api(`{"name":"m","params":[{"name":"x","schema":{"type":["array","null"],"items":[]}}]}`, `"A":{"enum":[1,null]},"B":{}`)))

	f.Fuzz(func(t *testing.T, oldJSON, newJSON []byte) {
		if r, err := Compare(oldJSON, newJSON, Options{CompareMeta: true}); err == nil {
			_ = r.Text()

			if size := utf8.RuneCountInString(r.Markdown()); size > maxMarkdown {
				t.Errorf("Markdown has %d characters", size)
			}
		}

		if r, err := Compare(oldJSON, oldJSON, Options{CompareMeta: true}); err == nil && r.Level != None {
			t.Errorf("a schema differs from itself: %s", r.Text())
		}
	})
}
