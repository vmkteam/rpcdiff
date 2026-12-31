package diff

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	maxAffected = 5   // methods listed under a changed model
	maxMethods  = 50  // added or removed methods
	maxNames    = 10  // names in other long lists
	maxValue    = 120 // characters of an old or a new value
)

// Text returns the report for people. It is short enough for a chat: changes are grouped,
// long lists and values are cut, texts of descriptions are left out. JSON has everything.
func (r *Report) Text() string {
	return r.render(plainText)
}

func (r *Report) render(st style) string {
	if len(r.Changes) == 0 {
		return "There is no difference between schemas\n"
	}

	var counts, sections []string

	for _, s := range []struct {
		level Level
		count int
		title string
	}{
		{Breaking, r.Breaking, "Breaking"},
		{Dangerous, r.Dangerous, "Dangerous"},
		{NonBreaking, r.NonBreaking, "Non-breaking"},
	} {
		if s.count > 0 {
			lines := newSection(st, s.level, r.Changes).lines()
			counts = append(counts, fmt.Sprintf("%d %s", s.count, s.level))
			sections = append(sections, "\n"+st.heading(s.level, s.title+" changes")+"\n"+strings.Join(lines, "\n")+"\n")
		}
	}

	summary := fmt.Sprintf("New schema has %s changes", r.Level)

	return st.bold(summary) + ": " + strings.Join(counts, ", ") + "\n" + strings.Join(sections, "")
}

// title tells what happened. A title with a noun is about names after it, like "added model".
type title struct {
	text string
	noun bool
}

func (t title) render(count int) string {
	if t.noun && count > 1 {
		return t.text + "s"
	}

	return t.text
}

// group is names with one title.
type group struct {
	title title
	names []string
}

// groups are in the order of the first appearance.
type groups []group

func (gg *groups) add(t title, name string) {
	i := slices.IndexFunc(*gg, func(g group) bool { return g.title == t })
	if i < 0 {
		*gg = append(*gg, group{title: t, names: []string{name}})
		return
	}

	if g := &(*gg)[i]; !slices.Contains(g.names, name) {
		g.names = append(g.names, name)
	}
}

func (gg *groups) lines(limit int) []string {
	lines := make([]string, 0, len(*gg))
	for _, g := range *gg {
		lines = append(lines, fmt.Sprintf("- %s: %s", g.title.render(len(g.names)), list(g.names, limit)))
	}

	return lines
}

// subject is a method or a model with its changes.
type subject struct {
	key   string // what to group by
	name  string
	facts groups // what happened to arguments and fields
	uses  []string
}

// section is all changes of one level.
type section struct {
	style    style
	methods  groups // added and removed methods
	subjects []*subject
	errors   groups // change of an error -> methods
	models   groups // added and removed models
	texts    groups // places with a changed description
	other    groups
}

func newSection(st style, level Level, changes []Change) *section {
	s := &section{style: st}

	for _, c := range changes {
		if c.Level == level {
			s.add(c)
		}
	}

	return s
}

func (s *section) add(c Change) {
	st := s.style

	switch {
	case c.Method == "" && c.Model == "":
		s.other.add(title{text: fmt.Sprintf("changed %s %s", c.Object, st.code(c.Attr))}, st.values(c))
	case c.Object == ObjectMethod && c.Action != Changed:
		s.methods.add(title{string(c.Action) + " method", true}, st.code(c.Method))
	case c.Object == ObjectModel && c.Action != Changed:
		s.models.add(title{string(c.Action) + " model", true}, st.code(c.Model))
	case c.Object == ObjectError:
		s.errors.add(title{text: st.errorFact(c)}, st.code(c.Method))
	case c.Attr == AttrDescription || c.Attr == AttrSummary:
		s.texts.add(title{"changed description", true}, st.code(textPlace(c)))
	default:
		s.subject(c).facts.add(st.fact(c))
	}
}

func (s *section) subject(c Change) *subject {
	key := c.Method + c.Model // a change has only one of them
	if n := len(s.subjects); n > 0 && s.subjects[n-1].key == key {
		return s.subjects[n-1]
	}

	sub := &subject{key: key, name: s.style.code(key)}
	if len(c.Requests) > 0 {
		sub.uses = append(sub.uses, "in requests: "+list(s.style.codes(c.Requests), maxAffected))
	}

	if len(c.Responses) > 0 {
		sub.uses = append(sub.uses, "in responses: "+list(s.style.codes(c.Responses), maxAffected))
	}

	s.subjects = append(s.subjects, sub)

	return sub
}

func (s *section) lines() []string {
	lines := s.methods.lines(maxMethods)
	for _, sub := range s.subjects {
		lines = append(lines, sub.lines(s.style.nested)...)
	}

	return slices.Concat(lines, s.errors.lines(maxNames), s.models.lines(maxNames), s.texts.lines(maxNames), s.other.lines(maxNames))
}

func (s *subject) lines(nested string) []string {
	facts := make([]string, 0, len(s.facts))
	for _, g := range s.facts {
		facts = append(facts, g.title.render(len(g.names))+" "+list(g.names, maxNames))
	}

	first := "- " + s.name
	if len(facts) == 1 {
		first += ": " + facts[0]
		facts = nil
	}

	lines := make([]string, 0, 1+len(facts)+len(s.uses))
	lines = append(lines, first)

	for _, line := range append(facts, s.uses...) {
		lines = append(lines, nested+line)
	}

	return lines
}

// fact splits a change into what happened and to what. Facts of one kind share a line.
func (st style) fact(c Change) (what title, name string) {
	place := st.place(c)

	switch {
	case c.Object == ObjectResult && c.Action != Changed:
		return title{text: string(c.Action) + " response:"}, st.typeName(typeOf(c))
	case c.Action != Changed:
		return title{string(c.Action) + " " + target(c), true}, st.code(c.Name)
	case c.Attr == AttrRequired && c.New == true:
		return title{text: "now required:"}, place
	case c.Attr == AttrRequired:
		return title{text: "now optional:"}, place
	case c.Attr == AttrDeprecated && c.New == true:
		return title{text: "now deprecated:"}, place
	case c.Attr == AttrDeprecated:
		return title{text: "not deprecated anymore:"}, place
	case c.Attr == AttrType:
		return title{text: place + ":"}, st.typeName(c.Old) + " → " + st.typeName(c.New)
	case c.Attr == AttrEnum:
		return title{text: place + ":"}, st.enumFact(c)
	}

	return title{text: place + ":"}, st.code(c.Attr) + " " + st.values(c)
}

// target names an added or removed argument or field. It tells that a field is required only
// when it matters: a new field of a response is always there, it asks nothing from a client.
func target(c Change) string {
	noun := "field"
	matters := c.Action == Added && c.dir.has(request) || c.Action == Removed && c.dir.has(response)

	if c.Object == ObjectParam {
		noun, matters = "arg", true
	}

	switch {
	case !c.Required:
		return "optional " + noun
	case matters:
		return "required " + noun
	}

	return noun
}

func (st style) errorFact(c Change) string {
	if c.Action == Changed {
		return fmt.Sprintf("error %s: %s", c.Name, st.values(c))
	}

	return fmt.Sprintf("error %s %s %s", c.Name, c.Action, st.quote(typeOf(c)))
}

func (st style) enumFact(c Change) string {
	oldEnum, _ := c.Old.([]any)
	newEnum, _ := c.New.([]any)

	if len(oldEnum) == 0 || len(newEnum) == 0 {
		return "values " + st.values(c)
	}

	var parts []string

	if added := missingValues(newEnum, oldEnum); len(added) > 0 {
		parts = append(parts, "added values "+st.quoteAll(added))
	}

	if removed := missingValues(oldEnum, newEnum); len(removed) > 0 {
		parts = append(parts, "removed values "+st.quoteAll(removed))
	}

	return strings.Join(parts, ", ")
}

// place names the changed part of a method or a model.
func (st style) place(c Change) string {
	base := string(c.Object)

	switch c.Object {
	case ObjectParam:
		return "arg " + st.code(c.Name)
	case ObjectResult:
		base = "response"
	case ObjectModel:
		base = "type"
	case ObjectField:
		base = ""
	case ObjectMethod, ObjectError, ObjectOpenRPC, ObjectInfo, ObjectServers:
	}

	if c.Name == "" {
		return base // it is not a name from a schema
	}

	return st.code(base + c.Name)
}

func textPlace(c Change) string {
	if c.Object == ObjectParam {
		return fmt.Sprintf("%s(%s)", c.Method, c.Name)
	}

	if c.Object == ObjectField {
		return c.Method + c.Model + "." + c.Name
	}

	return c.Method + c.Model
}

func typeOf(c Change) any {
	if c.Action == Removed {
		return c.Old
	}

	return c.New
}

func (st style) typeName(v any) string {
	return st.code(fmt.Sprint(v))
}

func (st style) values(c Change) string {
	return st.quote(c.Old) + " → " + st.quote(c.New)
}

func (st style) quote(v any) string {
	switch v := v.(type) {
	case nil:
		return "none"
	case string:
		return st.code(strconv.Quote(cut(v)))
	}

	data, err := json.Marshal(v)
	if err != nil {
		return st.code(cut(fmt.Sprint(v)))
	}

	return st.code(cut(string(data)))
}

func (st style) quoteAll(values []any) string {
	result := make([]string, 0, len(values))
	for _, v := range values {
		result = append(result, st.quote(v))
	}

	return list(result, maxNames)
}

func cut(s string) string {
	if r := []rune(s); len(r) > maxValue {
		return string(r[:maxValue]) + "…"
	}

	return s
}

func list(names []string, limit int) string {
	// One more name takes as much space as the words about it.
	if len(names) <= limit+1 {
		return strings.Join(names, ", ")
	}

	return fmt.Sprintf("%s and %d more", strings.Join(names[:limit], ", "), len(names)-limit)
}
