package diff

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "update golden files")

// api builds a document from JSON of methods and models.
func api(methods, models string) string {
	return fmt.Sprintf(`{"openrpc":"1.2.6","methods":[%s],"components":{"schemas":{%s}}}`, methods, models)
}

func compareJSON(t *testing.T, oldJSON, newJSON string) *Report {
	t.Helper()

	r, err := Compare([]byte(oldJSON), []byte(newJSON), Options{})
	require.NoError(t, err)

	return r
}

// short returns changes in one line each: level action object place attribute.
func short(r *Report) []string {
	result := make([]string, 0, len(r.Changes))
	for _, c := range r.Changes {
		line := fmt.Sprintf("%s: %s %s %s %s %s", c.Level, c.Action, c.Object, c.Method+c.Model, c.Name, c.Attr)
		result = append(result, strings.Join(strings.Fields(line), " "))
	}

	return result
}

func TestCompareMethods(t *testing.T) {
	cases := []struct {
		name     string
		old, new string
		want     []string
	}{
		{
			name: "no changes",
			old:  `{"name":"books.Get","params":[]}`,
			new:  `{"name":"books.Get","params":[]}`,
			want: []string{},
		},
		{
			name: "method added and removed",
			old:  `{"name":"books.Get","params":[]}`,
			new:  `{"name":"books.List","params":[]}`,
			want: []string{"breaking: removed method books.Get", "non-breaking: added method books.List"},
		},
		{
			name: "each argument keeps its own name",
			old:  `{"name":"books.List","paramStructure":"by-name","params":[{"name":"author"},{"name":"genre"}]}`,
			new:  `{"name":"books.List","paramStructure":"by-name","params":[{"name":"limit"},{"name":"offset","required":true},{"name":"sort"}]}`,
			want: []string{
				"breaking: added param books.List offset",
				"non-breaking: removed param books.List author",
				"non-breaking: removed param books.List genre",
				"non-breaking: added param books.List limit",
				"non-breaking: added param books.List sort",
			},
		},
		{
			name: "argument became required and optional",
			old:  `{"name":"books.List","params":[{"name":"a"},{"name":"b","required":true}]}`,
			new:  `{"name":"books.List","params":[{"name":"a","required":true},{"name":"b"}]}`,
			want: []string{"breaking: changed param books.List a required", "non-breaking: changed param books.List b required"},
		},
		{
			name: "argument types: a wider one is fine",
			old:  `{"name":"books.List","params":[{"name":"a","schema":{"type":"integer"}},{"name":"b","schema":{"type":"number"}}]}`,
			new:  `{"name":"books.List","params":[{"name":"a","schema":{"type":"number"}},{"name":"b","schema":{"type":"integer"}}]}`,
			want: []string{"breaking: changed param books.List b type", "non-breaking: changed param books.List a type"},
		},
		{
			name: "response types: a narrower one is fine",
			old:  `{"name":"a.Get","result":{"schema":{"type":"integer"}}},{"name":"b.Get","result":{"schema":{"type":"number"}}}`,
			new:  `{"name":"a.Get","result":{"schema":{"type":"number"}}},{"name":"b.Get","result":{"schema":{"type":"integer"}}}`,
			want: []string{"breaking: changed result a.Get type", "non-breaking: changed result b.Get type"},
		},
		{
			name: "response became nullable",
			old:  `{"name":"books.Get","result":{"schema":{"type":"string"}}}`,
			new:  `{"name":"books.Get","result":{"schema":{"type":["string","null"]}}}`,
			want: []string{"breaking: changed result books.Get type"},
		},
		{
			name: "list in a response became nullable",
			old:  `{"name":"books.List","result":{"schema":{"type":"array","items":{"type":"string"}}}}`,
			new:  `{"name":"books.List","result":{"schema":{"type":["array","null"],"items":{"type":"string"}}}}`,
			want: []string{"breaking: changed result books.List type"},
		},
		{
			name: "response added and removed",
			old:  `{"name":"a.Get","result":null},{"name":"b.Get","result":{"schema":{"type":"string"}}}`,
			new:  `{"name":"a.Get","result":{"schema":{"type":"string"}}},{"name":"b.Get","result":null}`,
			want: []string{"breaking: removed result b.Get", "non-breaking: added result a.Get"},
		},
		{
			name: "null is no response",
			old:  `{"name":"a.Get","result":{"schema":{"type":"null"}}},{"name":"b.Get","result":{"schema":{"type":"string"}}},{"name":"c.Get","result":{"schema":{"type":"null"}}},{"name":"d.Get","result":{"summary":"Old","schema":{"type":"null"}}}`,
			new:  `{"name":"a.Get","result":{"schema":{"type":"string"}}},{"name":"b.Get","result":{"schema":{"type":"null"}}},{"name":"c.Get","result":null},{"name":"d.Get","result":{"summary":"New","schema":{"type":"null"}}}`,
			want: []string{
				"breaking: removed result b.Get",
				"non-breaking: added result a.Get",
				"non-breaking: changed result d.Get summary",
			},
		},
		{
			name: "errors",
			old:  `{"name":"books.Get","errors":[{"code":400,"message":"bad id"},{"code":404,"message":"not found"}]}`,
			new:  `{"name":"books.Get","errors":[{"code":400,"message":"bad book id"},{"code":409,"message":"conflict"}]}`,
			want: []string{
				"non-breaking: changed error books.Get 400 message",
				"non-breaking: removed error books.Get 404",
				"non-breaking: added error books.Get 409",
			},
		},
		{
			name: "way to pass arguments",
			old:  `{"name":"a","params":[{"name":"x"}]},{"name":"b","paramStructure":"by-name","params":[{"name":"x"}]},{"name":"c","paramStructure":"by-name","params":[{"name":"x"}]}`,
			new:  `{"name":"a","paramStructure":"by-name","params":[{"name":"x"}]},{"name":"b","paramStructure":"by-position","params":[{"name":"x"}]},{"name":"c","params":[{"name":"x"}]}`,
			want: []string{
				"breaking: changed method b paramStructure",
				"dangerous: changed method a paramStructure",
				"non-breaking: changed method c paramStructure",
			},
		},
		{
			name: "first argument of a method does not change the way to pass arguments",
			old:  `{"name":"books.List","params":[]}`,
			new:  `{"name":"books.List","paramStructure":"by-name","params":[{"name":"page"}]}`,
			want: []string{"non-breaking: added param books.List page"},
		},
		{
			name: "other ways to write the same type",
			old:  `{"name":"a","params":[{"name":"x","schema":{"type":"int"}},{"name":"y","schema":{"type":["null","float"]}},{"name":"z","schema":{"items":{"type":"string"}}}]}`,
			new:  `{"name":"a","params":[{"name":"x","schema":{"type":"integer"}},{"name":"y","schema":{"type":["number","null"]}},{"name":"z","schema":{"type":"array","items":{"type":"string"}}}]}`,
			want: []string{},
		},
		{
			name: "argument deprecated",
			old:  `{"name":"books.List","params":[{"name":"page"}]}`,
			new:  `{"name":"books.List","params":[{"name":"page","deprecated":true}]}`,
			want: []string{"non-breaking: changed param books.List page deprecated"},
		},
		{
			name: "a code with two messages",
			old:  `{"name":"books.Get","errors":[{"code":400,"message":"bad id"}]}`,
			new:  `{"name":"books.Get","errors":[{"code":400,"message":"bad id"},{"code":400,"message":"bad shelf","data":{"field":"shelf"}}]}`,
			want: []string{"non-breaking: changed error books.Get 400 data", "non-breaking: changed error books.Get 400 message"},
		},
		{
			name: "deprecated and texts",
			old:  `{"name":"books.List","summary":"List books.","params":[{"name":"page","description":"Page"}]}`,
			new:  `{"name":"books.List","summary":"Lists books.","deprecated":true,"params":[{"name":"page","description":"Page number"}]}`,
			want: []string{
				"non-breaking: changed method books.List deprecated",
				"non-breaking: changed method books.List summary",
				"non-breaking: changed param books.List page description",
			},
		},
		{
			name: "one text at a descriptor and at its schema is one change",
			old:  `{"name":"books.Get","result":{"summary":"Book","schema":{"type":"object","description":"Book"}}}`,
			new:  `{"name":"books.Get","result":{"summary":"A book","schema":{"type":"object","description":"A book"}}}`,
			want: []string{"non-breaking: changed result books.Get summary"},
		},
		{
			name: "inline object",
			old:  `{"name":"books.List","params":[{"name":"page","schema":{"type":"object","properties":{"size":{"type":"integer"}}}}]}`,
			new:  `{"name":"books.List","params":[{"name":"page","schema":{"type":"object","required":["no"],"properties":{"size":{"type":"integer"},"no":{"type":"integer"}}}}]}`,
			want: []string{"breaking: added field books.List page.no"},
		},
		{
			name: "list of inline objects in a response",
			old:  `{"name":"books.List","result":{"schema":{"type":"array","items":{"type":"object","properties":{"id":{"type":"integer"}}}}}}`,
			new:  `{"name":"books.List","result":{"schema":{"type":"array","items":{"type":"object"}}}}`,
			want: []string{"dangerous: removed field books.List result[].id"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, short(compareJSON(t, api(tc.old, ""), api(tc.new, ""))))
		})
	}
}

func TestCompareModels(t *testing.T) {
	const (
		in       = `{"name":"books.Add","params":[{"name":"book","required":true,"schema":{"$ref":"#/components/schemas/Book"}}]}`
		inOpt    = `{"name":"books.Add","params":[{"name":"book","schema":{"$ref":"#/components/schemas/Book"}}]}`
		inList   = `{"name":"books.Add","params":[{"name":"books","schema":{"type":"array","items":{"$ref":"#/components/schemas/Book"}}}]}`
		inTuple  = `{"name":"books.Add","params":[{"name":"books","schema":{"type":"array","items":[{"$ref":"#/components/schemas/Book"}]}}]}`
		inOneOf  = `{"name":"books.Add","params":[{"name":"book","schema":{"oneOf":[{"$ref":"#/components/schemas/Book"}]}}]}`
		out      = `{"name":"books.Get","result":{"schema":{"$ref":"#/components/schemas/Book"}}}`
		outMap   = `{"name":"books.Get","result":{"schema":{"type":"object","additionalProperties":{"$ref":"#/components/schemas/Book"}}}}`
		required = `"Book":{"type":"object","required":["isbn"],"properties":{"isbn":{"type":"string"}}}`
		optional = `"Book":{"type":"object","properties":{"isbn":{"type":"string"}}}`
		empty    = `"Book":{"type":"object"}`
		integer  = `"Book":{"type":"object","properties":{"isbn":{"type":"integer"}}}`
		enumAB   = `"Book":{"type":"object","properties":{"isbn":{"type":"string","enum":["a","b"]}}}`
		enumBC   = `"Book":{"type":"object","properties":{"isbn":{"type":"string","enum":["b","c"]}}}`
		enumABC  = `"Book":{"type":"object","properties":{"isbn":{"type":"string","enum":["a","b","c"]}}}`
	)

	cases := []struct {
		name     string
		methods  string
		old, new string
		want     string
	}{
		{"new required field, request", in, empty, required, "breaking: added field Book isbn"},
		{"new required field, optional argument", inOpt, empty, required, "breaking: added field Book isbn"},
		{"new required field, list in request", inList, empty, required, "breaking: added field Book isbn"},
		{"new required field, items as a list", inTuple, empty, required, "breaking: added field Book isbn"},
		{"new required field, oneOf in request", inOneOf, empty, required, "breaking: added field Book isbn"},
		{"new required field, response", out, empty, required, "non-breaking: added field Book isbn"},
		{"new required field, both", in + "," + out, empty, required, "breaking: added field Book isbn"},
		{"new optional field, request", in, empty, optional, "non-breaking: added field Book isbn"},
		{"new required field, unused model", "", empty, required, "non-breaking: added field Book isbn"},

		{"no required field, request", in, required, empty, "non-breaking: removed field Book isbn"},
		{"no required field, response", out, required, empty, "breaking: removed field Book isbn"},
		{"no required field, map in response", outMap, required, empty, "breaking: removed field Book isbn"},
		{"no optional field, response", out, optional, empty, "dangerous: removed field Book isbn"},

		{"field is required now, request", in, optional, required, "breaking: changed field Book isbn required"},
		{"field is required now, response", out, optional, required, "non-breaking: changed field Book isbn required"},
		{"field is optional now, request", in, required, optional, "non-breaking: changed field Book isbn required"},
		{"field is optional now, response", out, required, optional, "dangerous: changed field Book isbn required"},

		{"another type, request", in, optional, integer, "breaking: changed field Book isbn type"},
		{"another type, response", out, optional, integer, "breaking: changed field Book isbn type"},

		{"new value of enum, request", in, enumAB, enumABC, "non-breaking: changed field Book isbn enum"},
		{"new value of enum, response", out, enumAB, enumABC, "dangerous: changed field Book isbn enum"},
		{"no value of enum, request", in, enumABC, enumBC, "breaking: changed field Book isbn enum"},
		{"no value of enum, response", out, enumABC, enumBC, "non-breaking: changed field Book isbn enum"},
		{"enum instead of any string, request", in, optional, enumAB, "breaking: changed field Book isbn enum"},
		{"any string instead of enum, response", out, enumAB, optional, "dangerous: changed field Book isbn enum"},

		{"other fields have a type now", in, optional, `"Book":{"type":"object","properties":{"isbn":{"type":"string"}},"additionalProperties":{"type":"integer"}}`, "breaking: changed model Book {} type"},
		{"another set of types", out, `"Book":{"oneOf":[{"type":"string"}]}`, `"Book":{"oneOf":[{"type":"integer"}]}`, "dangerous: changed model Book oneOf"},
		{"set of types instead of any", out, `"Book":{}`, `"Book":{"oneOf":[{"type":"integer"}]}`, "dangerous: changed model Book oneOf"},
		{"required and not described, request", in, empty, `"Book":{"type":"object","required":["isbn"]}`, "breaking: added field Book isbn"},
		{"described later", in, `"Book":{"type":"object","required":["isbn"]}`, required, "breaking: changed field Book isbn type"},
		{"list of several types", in, `"Book":{"type":"array","items":[{"type":"string"},{"type":"string"}]}`, `"Book":{"type":"array","items":[{"type":"string"},{"type":"integer"}]}`, "dangerous: changed model Book items"},
		{"another format", out, `"Book":{"type":"string"}`, `"Book":{"type":"string","format":"uuid"}`, "non-breaking: changed model Book format"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := compareJSON(t, api(tc.methods, tc.old), api(tc.methods, tc.new))
			assert.Equal(t, []string{tc.want}, short(r))
		})
	}
}

// A method refers to another model: only its structure matters.
func TestCompareReplacedModel(t *testing.T) {
	const (
		book    = `"Book":{"type":"object","required":["id","title"],"properties":{"id":{"type":"integer"},"title":{"type":"string"}}}`
		same    = `"Volume":{"type":"object","required":["id","title"],"properties":{"id":{"type":"integer"},"title":{"type":"string"}}}`
		smaller = `"Volume":{"type":"object","required":["id"],"properties":{"id":{"type":"integer"}}}`
		nodeA   = `"Book":{"type":"object","properties":{"next":{"$ref":"#/components/schemas/Book"}}}`
		nodeB   = `"Volume":{"type":"object","properties":{"next":{"$ref":"#/components/schemas/Volume"}}}`
		text    = `"Volume":{"type":"string"}`
	)

	const (
		inRequest  = `{"name":"m","params":[{"name":"x","schema":{"$ref":"#/components/schemas/%s"}}]}`
		inResponse = `{"name":"m","result":{"schema":{"$ref":"#/components/schemas/%s"}}}`
		inList     = `{"name":"m","result":{"schema":{"type":"array","items":{"$ref":"#/components/schemas/%s"}}}}`
	)

	cases := []struct {
		name     string
		method   string
		old, new string
		want     Level
	}{
		{"same fields, request", inRequest, book, same, NonBreaking},
		{"same fields, response", inResponse, book, same, NonBreaking},
		{"less fields, request", inRequest, book, smaller, NonBreaking},
		{"less fields, response", inResponse, book, smaller, Breaking},
		{"recursive models", inResponse, nodeA, nodeB, NonBreaking},
		{"list of the same fields", inList, book, same, NonBreaking},
		{"list of less fields", inList, book, smaller, Breaking},
		{"another set of types", inResponse, `"Book":{"oneOf":[{"type":"string"}]}`, `"Volume":{"oneOf":[{"type":"integer"}]}`, Dangerous},
		{"not an object", inResponse, book, text, Breaking},
		{"no such model", inResponse, book, "", Breaking},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := compareJSON(t, api(fmt.Sprintf(tc.method, "Book"), tc.old), api(fmt.Sprintf(tc.method, "Volume"), tc.new))
			assert.Equal(t, tc.want, r.Level, r.Text())
		})
	}
}

// A recursive model has no end when it is compared with a type that has no fields to stop at.
func TestCompareRecursiveModelWithAnyType(t *testing.T) {
	const (
		tree   = `"Tree":{"type":"object","additionalProperties":{"$ref":"#/components/schemas/Tree"}}`
		nested = `"Tree":{"type":"array","items":{"$ref":"#/components/schemas/Tree"}}`
		toTree = `{"$ref":"#/components/schemas/Tree"}`
	)

	inRequest := func(schema string) string { return `{"name":"m","params":[{"name":"x","schema":` + schema + `}]}` }
	inResponse := func(schema string) string { return `{"name":"m","result":{"schema":` + schema + `}}` }

	cases := []struct {
		name     string
		method   func(schema string) string
		old, new string
		models   string
		want     Level
	}{
		{"response, any to map", inResponse, `{}`, toTree, tree, NonBreaking},
		{"response, object to map", inResponse, `{"type":"object"}`, toTree, tree, NonBreaking},
		{"response, map to any", inResponse, toTree, `{}`, tree, Breaking},
		{"request, map to any", inRequest, toTree, `{}`, tree, NonBreaking},
		{"request, list to any", inRequest, toTree, `{}`, nested, NonBreaking},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := compareJSON(t, api(tc.method(tc.old), tc.models), api(tc.method(tc.new), tc.models))
			assert.Equal(t, tc.want, r.Level, r.Text())
		})
	}
}

// Order matters only to clients that pass arguments by position.
func TestCompareParamOrder(t *testing.T) {
	const (
		a = `{"name":"a","required":true}`
		b = `{"name":"b"}`
		c = `{"name":"c"}`
	)

	list := func(params ...string) string { return strings.Join(params, ",") }

	cases := []struct {
		name      string
		structure string
		old, new  string
		want      Level
	}{
		{name: "swapped", structure: "by-position", old: list(a, b), new: list(b, a), want: Breaking},
		{name: "optional one goes first", structure: "by-position", old: list(a), new: list(b, a), want: Breaking},
		{name: "first one removed", structure: "by-position", old: list(b, c), new: list(c), want: Breaking},
		{name: "optional one goes last", structure: "by-position", old: list(a), new: list(a, b), want: NonBreaking},
		{name: "last one removed", structure: "by-position", old: list(a, b), new: list(a), want: NonBreaking},
		{name: "swapped, either", structure: "either", old: list(a, b), new: list(b, a), want: Dangerous},
		{name: "swapped, by name", structure: "by-name", old: list(a, b), new: list(b, a), want: None},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := func(params string) string {
				return api(`{"name":"m","paramStructure":"`+tc.structure+`","params":[`+params+`]}`, "")
			}

			r := compareJSON(t, doc(tc.old), doc(tc.new))
			assert.Equal(t, tc.want, r.Level, r.Text())
		})
	}

	r := compareJSON(t, api(`{"name":"m","params":[`+list(a, b)+`]}`, ""), api(`{"name":"m","params":[`+list(b, a)+`]}`, ""))
	assert.Contains(t, r.Text(), `- m: method: paramOrder ["a","b"] → ["b","a"]`, "either is the default")
}

// Methods that share a response refer to a content descriptor.
func TestCompareSharedDescriptor(t *testing.T) {
	doc := func(ref string) string {
		return `{"openrpc":"1.2.6","methods":[{"name":"books.Delete","result":{"$ref":"#/components/contentDescriptors/` + ref + `"}}],
			"components":{"contentDescriptors":{
				"Bool":{"name":"Bool","schema":{"type":"boolean"}},
				"Flag":{"name":"Flag","schema":{"type":"boolean"}},
				"Text":{"name":"Text","schema":{"type":"string"}}}}}`
	}

	assert.Equal(t, []string{"breaking: changed result books.Delete type"}, short(compareJSON(t, doc("Bool"), doc("Text"))))
	assert.Empty(t, compareJSON(t, doc("Bool"), doc("Flag")).Changes)
	assert.Equal(t, Breaking, compareJSON(t, doc("Bool"), doc("Lost")).Level, "no such descriptor")
}

// Methods refer to a shared error, a change of it is a change of each method.
func TestCompareSharedErrors(t *testing.T) {
	doc := func(message string) string {
		const ref = `"errors":[{"$ref":"#/components/errors/NotFound"}]`

		return `{"openrpc":"1.2.6","methods":[{"name":"books.Get",` + ref + `},{"name":"readers.Get",` + ref + `}],
			"components":{"errors":{"NotFound":{"code":404,"message":"` + message + `"}}}}`
	}

	r := compareJSON(t, doc("not found"), doc("no such item"))
	assert.Contains(t, r.Text(), `- error 404: "not found" → "no such item": books.Get, readers.Get`)
}

func TestCompareOpenRPCVersion(t *testing.T) {
	r := compareJSON(t, `{"openrpc":"1.2.6"}`, `{"openrpc":"1.3.2"}`)
	assert.Equal(t, []string{"non-breaking: changed openrpc version"}, short(r))
	assert.Contains(t, r.Text(), `- changed openrpc version: "1.2.6" → "1.3.2"`)
}

// Models may refer to each other and to nothing else.
func TestCompareEndlessReference(t *testing.T) {
	const loop = `"A":{"$ref":"#/components/schemas/B"},"B":{"$ref":"#/components/schemas/A"}`

	method := `{"name":"m","result":{"schema":{"$ref":"#/components/schemas/%s"}}}`
	r := compareJSON(t, api(fmt.Sprintf(method, "A"), loop), api(fmt.Sprintf(method, "B"), loop))
	assert.Equal(t, []string{"breaking: changed result m type"}, short(r))
}

func TestAffectedMethods(t *testing.T) {
	const (
		shelf = `"Shelf":{"type":"object","properties":{"books":{"type":"array","items":{"$ref":"#/components/schemas/Book"}}}}`
		add   = `{"name":"books.Add","params":[{"name":"book","schema":{"$ref":"#/components/schemas/Book"}}]}`
		get   = `{"name":"shelves.Get","result":{"schema":{"$ref":"#/components/schemas/Shelf"}}}`
		fresh = `{"name":"shelves.List","result":{"schema":{"$ref":"#/components/schemas/Shelf"}}}`
		empty = `"Book":{"type":"object"}`
		field = `"Book":{"type":"object","required":["id"],"properties":{"id":{"type":"integer"}}}`
	)

	t.Run("directly and through other models", func(t *testing.T) {
		r := compareJSON(t, api(add+","+get, shelf+","+empty), api(add+","+get+","+fresh, shelf+","+field))
		require.Len(t, r.Changes, 2)
		assert.Equal(t, "Book", r.Changes[0].Model)
		assert.Equal(t, []string{"books.Add"}, r.Changes[0].Requests)
		assert.Equal(t, []string{"shelves.Get"}, r.Changes[0].Responses, "a new method has no old clients")
	})

	t.Run("only a new method uses the model", func(t *testing.T) {
		newAdd := strings.Replace(add, "books.Add", "books.Create", 1)
		r := compareJSON(t, api("", empty), api(newAdd, field))
		require.Len(t, r.Changes, 2)
		assert.Equal(t, NonBreaking, r.Level)
		assert.Equal(t, []string{"books.Create"}, r.Changes[1].Requests)
	})
}

func TestCompareOrder(t *testing.T) {
	oldJSON, newJSON := readFile(t, "old.json"), readFile(t, "new.json")
	want := compareJSON(t, oldJSON, newJSON).Text()

	for range 50 {
		require.Equal(t, want, compareJSON(t, oldJSON, newJSON).Text())
	}
}

func TestCompareErrors(t *testing.T) {
	valid := api("", "")

	cases := []struct {
		name     string
		old, new string
		want     string
	}{
		{"empty", "", valid, "parse old schema: unexpected end of JSON input"},
		{"html", valid, "<html></html>", "parse new schema: invalid character '<'"},
		{"another JSON", `{"error":"unavailable"}`, valid, "parse old schema: not an OpenRPC document"},
		{"bad type", valid, api("", `"Book":{"type":1}`), "parse new schema: type: "},
		{"bad list of types", valid, api("", `"Book":{"type":[1]}`), "parse new schema: type: "},
		{"bad items", valid, api("", `"Book":{"items":[1]}`), "parse new schema: items: "},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compare([]byte(tc.old), []byte(tc.new), Options{})
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestCompareMeta(t *testing.T) {
	doc := func(version string) []byte {
		return []byte(`{"openrpc":"1.2.6","info":{"title":"Library","version":"` + version + `","description":"Books ` + version + `"},"servers":[{"url":"https://` + version + `.example.com"}],"methods":[]}`)
	}

	r, err := Compare(doc("v1"), doc("v2"), Options{})
	require.NoError(t, err)
	assert.Equal(t, None, r.Level)

	r, err = Compare(doc("v1"), doc("v2"), Options{CompareMeta: true})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"non-breaking: changed info description",
		"non-breaking: changed info version",
		"non-breaking: changed servers list",
	}, short(r))
	assert.Contains(t, r.Text(), `- changed info description: "Books v1" → "Books v2"`)
}

func TestGolden(t *testing.T) {
	r := compareJSON(t, readFile(t, "old.json"), readFile(t, "new.json"))
	data, err := json.MarshalIndent(r, "", "  ")
	require.NoError(t, err)

	golden(t, "report.txt", r.Text())
	golden(t, "report.md", r.Markdown())
	golden(t, "report.json", string(data)+"\n")
}

// A script tells "no enum" by a missing value.
func TestRemovedEnumInJSON(t *testing.T) {
	method := `{"name":"m","params":[{"name":"x","schema":{"type":"string"%s}}]}`
	r := compareJSON(t, api(fmt.Sprintf(method, `,"enum":["a"]`), ""), api(fmt.Sprintf(method, ""), ""))

	data, err := json.Marshal(r.Changes)
	require.NoError(t, err)
	assert.JSONEq(t, `[{"level":"non-breaking","action":"changed","object":"param","method":"m","name":"x","attr":"enum","old":["a"]}]`, string(data))
}

func TestNoDifference(t *testing.T) {
	r := compareJSON(t, readFile(t, "old.json"), readFile(t, "old.json"))
	assert.Equal(t, "There is no difference between schemas\n", r.Text())

	data, err := json.Marshal(r)
	require.NoError(t, err)
	assert.JSONEq(t, `{"level":"none","breaking":0,"dangerous":0,"nonBreaking":0,"changes":[]}`, string(data))
}

func readFile(t testing.TB, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)

	return string(data)
}

func golden(t *testing.T, name, got string) {
	t.Helper()

	if *update {
		require.NoError(t, os.WriteFile(filepath.Join("testdata", name), []byte(got), 0o600))
	}

	assert.Equal(t, readFile(t, name), got)
}
