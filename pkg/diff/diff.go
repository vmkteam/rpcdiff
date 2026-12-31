// Package diff compares two OpenRPC documents and tells which changes break clients.
package diff

import (
	"cmp"
	"fmt"
	"slices"
)

// Level tells what a change does to a client that was built for the old schema.
type Level int

const (
	None        Level = iota // no changes
	NonBreaking              // the client keeps working
	Dangerous                // the client may misbehave
	Breaking                 // the client fails
)

func (l Level) String() string {
	switch l {
	case None:
		return "none"
	case NonBreaking:
		return "non-breaking"
	case Dangerous:
		return "dangerous"
	case Breaking:
		return "breaking"
	}

	return ""
}

func (l Level) MarshalText() ([]byte, error) {
	return []byte(l.String()), nil
}

type Action string

const (
	Added   Action = "added"
	Removed Action = "removed"
	Changed Action = "changed"
)

type Object string

const (
	ObjectMethod  Object = "method"
	ObjectParam   Object = "param"
	ObjectResult  Object = "result"
	ObjectError   Object = "error"
	ObjectModel   Object = "model" // a schema in components
	ObjectField   Object = "field" // a property of a model or of an inline object
	ObjectOpenRPC Object = "openrpc"
	ObjectInfo    Object = "info"
	ObjectServers Object = "servers"
)

// Attributes of a changed object. Other JSON Schema keywords go by their own names.
const (
	AttrType           = "type"
	AttrRequired       = "required"
	AttrEnum           = "enum"
	AttrDeprecated     = "deprecated"
	AttrSummary        = "summary"
	AttrDescription    = "description"
	AttrMessage        = "message"
	AttrData           = "data"
	AttrParamStructure = "paramStructure"
	AttrParamOrder     = "paramOrder"
)

// Change is one difference between two schemas.
type Change struct {
	Level  Level  `json:"level"`
	Action Action `json:"action"`
	Object Object `json:"object"`

	Method string `json:"method,omitempty"`
	Model  string `json:"model,omitempty"`
	Name   string `json:"name,omitempty"` // argument, path of a field or code of an error
	Attr   string `json:"attr,omitempty"` // what is changed, for the changed action only

	Required bool `json:"required,omitempty"` // for an added or removed argument or field
	Old      any  `json:"old,omitempty"`      // type of a removed object or the old value
	New      any  `json:"new,omitempty"`      // type of an added object or the new value

	Requests  []string `json:"requests,omitempty"`  // methods that take the model
	Responses []string `json:"responses,omitempty"` // methods that return the model

	dir direction // who sends the changed data, it decides the level
}

// Report is a list of changes, the worst ones first.
type Report struct {
	Level       Level    `json:"level"` // the worst level of all changes
	Breaking    int      `json:"breaking"`
	Dangerous   int      `json:"dangerous"`
	NonBreaking int      `json:"nonBreaking"`
	Changes     []Change `json:"changes"`
}

type Options struct {
	CompareMeta bool // compare info and servers too
}

// Compare compares two OpenRPC documents in JSON.
func Compare(oldJSON, newJSON []byte, opts Options) (*Report, error) {
	oldDoc, err := parseDocument(oldJSON)
	if err != nil {
		return nil, fmt.Errorf("parse old schema: %w", err)
	}

	newDoc, err := parseDocument(newJSON)
	if err != nil {
		return nil, fmt.Errorf("parse new schema: %w", err)
	}

	return newReport(compareDocuments(oldDoc, newDoc, opts)), nil
}

func newReport(changes []Change) *Report {
	slices.SortStableFunc(changes, func(a, b Change) int {
		return cmp.Or(
			cmp.Compare(b.Level, a.Level),
			cmp.Compare(a.Model, b.Model), // methods have no model, they go first
			cmp.Compare(a.Method, b.Method),
			cmp.Compare(a.Object, b.Object),
			cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.Action, b.Action),
			cmp.Compare(a.Attr, b.Attr),
		)
	})

	r := &Report{Changes: changes}
	for _, c := range changes {
		r.Level = max(r.Level, c.Level)

		switch c.Level {
		case Breaking:
			r.Breaking++
		case Dangerous:
			r.Dangerous++
		case NonBreaking, None:
			r.NonBreaking++
		}
	}

	return r
}
