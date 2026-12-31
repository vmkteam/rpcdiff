package diff

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	typeAny     = "any"
	typeArray   = "array"
	typeInteger = "integer"
	typeNull    = "null"
	typeNumber  = "number"
	typeObject  = "object"
	typeUnknown = "unknown"
)

// anySchema stands for no schema: it allows everything.
var anySchema = &schema{}

var errNotOpenRPC = errors.New(`not an OpenRPC document: no "openrpc" version`)

// document is the part of an OpenRPC document that matters to a client.
type document struct {
	OpenRPC    string         `json:"openrpc"`
	Info       map[string]any `json:"info"`
	Servers    any            `json:"servers"`
	Methods    []method       `json:"methods"`
	Components struct {
		Schemas            map[string]*schema     `json:"schemas"`
		ContentDescriptors map[string]*descriptor `json:"contentDescriptors"`
		Errors             map[string]*rpcError   `json:"errors"`
	} `json:"components"`
}

type method struct {
	Name           string       `json:"name"`
	Summary        string       `json:"summary"`
	Description    string       `json:"description"`
	ParamStructure string       `json:"paramStructure"`
	Deprecated     bool         `json:"deprecated"`
	Params         []descriptor `json:"params"`
	Result         *descriptor  `json:"result"`
	Errors         []rpcError   `json:"errors"`
}

// descriptor describes an argument or a response of a method.
type descriptor struct {
	Ref         string  `json:"$ref"`
	Name        string  `json:"name"`
	Summary     string  `json:"summary"`
	Description string  `json:"description"`
	Required    bool    `json:"required"`
	Deprecated  bool    `json:"deprecated"`
	Schema      *schema `json:"schema"`
}

// hasValue tells a real response from none. Generators describe none as null.
func (d *descriptor) hasValue() bool {
	return d != nil && (d.Schema == nil || !slices.Equal(d.Schema.Types, []string{typeNull}))
}

type rpcError struct {
	Ref     string `json:"$ref"`
	Code    int64  `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

// schema is a JSON Schema. Keywords without a field of their own are in Rest.
type schema struct {
	Ref         string
	Types       []string
	Description string
	Required    []string
	Properties  map[string]*schema
	Items       *schema // elements of an array
	Values      *schema // values of a map: additionalProperties
	Enum        []any
	Rest        map[string]any
}

func parseDocument(data []byte) (*document, error) {
	var doc document
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}

	if doc.OpenRPC == "" {
		return nil, errNotOpenRPC
	}

	return &doc, nil
}

// UnmarshalJSON accepts every form of a schema: an object or a boolean, one type or
// a list of types, one schema of items or a list of them.
func (s *schema) UnmarshalJSON(data []byte) error {
	*s = schema{}

	if data[0] != '{' {
		var allowed bool // true and false are schemas too

		return json.Unmarshal(data, &allowed)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	for key, value := range raw {
		if err := s.setKeyword(key, value); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}

	// A schema may require a property and tell nothing else about it.
	for _, name := range s.Required {
		if s.Properties[name] != nil {
			continue
		}

		if s.Properties == nil {
			s.Properties = map[string]*schema{}
		}

		s.Properties[name] = anySchema
	}

	return nil
}

func (s *schema) setKeyword(key string, value json.RawMessage) error {
	switch key {
	case "$ref":
		return json.Unmarshal(value, &s.Ref)
	case "description":
		return json.Unmarshal(value, &s.Description)
	case "required":
		return json.Unmarshal(value, &s.Required)
	case "properties":
		return json.Unmarshal(value, &s.Properties)
	case "enum":
		return json.Unmarshal(value, &s.Enum)
	case "type":
		return s.setTypes(value)
	case "items":
		if ok, err := s.setItems(value); ok || err != nil {
			return err
		}
	case "additionalProperties":
		if string(value) != "false" {
			return json.Unmarshal(value, &s.Values)
		}
	}

	var v any
	if err := json.Unmarshal(value, &v); err != nil {
		return err
	}

	if s.Rest == nil {
		s.Rest = map[string]any{}
	}

	s.Rest[key] = v

	return nil
}

func (s *schema) setTypes(value json.RawMessage) error {
	if value[0] == '[' {
		if err := json.Unmarshal(value, &s.Types); err != nil {
			return err
		}
	} else {
		var t string
		if err := json.Unmarshal(value, &t); err != nil {
			return err
		}

		s.Types = []string{t}
	}

	for i, t := range s.Types {
		switch t {
		case "int":
			s.Types[i] = typeInteger
		case "float":
			s.Types[i] = typeNumber
		}
	}

	slices.Sort(s.Types)

	return nil
}

// setItems returns false for a list of several schemas: elements have no common type.
func (s *schema) setItems(value json.RawMessage) (bool, error) {
	if value[0] != '[' {
		return true, json.Unmarshal(value, &s.Items)
	}

	var list []*schema
	if err := json.Unmarshal(value, &list); err != nil {
		return false, err
	}

	if len(list) > 1 {
		return false, nil
	}

	if len(list) == 1 {
		s.Items = list[0]
	}

	return true, nil
}

// kinds returns JSON types of a value, nil is any type.
func (s *schema) kinds() []string {
	switch {
	case len(s.Types) > 0:
		return s.Types
	case s.Items != nil:
		return []string{typeArray}
	case len(s.Properties) > 0 || s.Values != nil:
		return []string{typeObject}
	}

	return nil
}

func (s *schema) isRequired(property string) bool {
	return slices.Contains(s.Required, property)
}

// String returns a short name of the type: integer, []Book, map[string]Book, []Book|null.
// Different types have different names, unless they are inline objects.
func (s *schema) String() string {
	if s == nil {
		return typeAny
	}

	if s.Ref != "" {
		return cmp.Or(refName(s.Ref), typeUnknown)
	}

	kinds := slices.Clone(s.kinds())
	for i, kind := range kinds {
		switch {
		case kind == typeArray:
			kinds[i] = "[]" + s.Items.String()
		case kind == typeObject && s.Values != nil && len(s.Properties) == 0:
			kinds[i] = "map[string]" + s.Values.String()
		}
	}

	return cmp.Or(strings.Join(kinds, "|"), typeAny)
}

// walkRefs calls fn with the name of each model the schema refers to directly.
func (s *schema) walkRefs(fn func(model string)) {
	if s == nil {
		return
	}

	if s.Ref != "" {
		fn(refName(s.Ref))
	}

	for _, p := range s.Properties {
		p.walkRefs(fn)
	}

	s.Items.walkRefs(fn)
	s.Values.walkRefs(fn)

	for _, v := range s.Rest {
		walkRawRefs(v, fn)
	}
}

// walkRawRefs finds references in keywords that are kept as they are: oneOf, allOf and others.
func walkRawRefs(v any, fn func(model string)) {
	switch v := v.(type) {
	case []any:
		for _, item := range v {
			walkRawRefs(item, fn)
		}
	case map[string]any:
		if ref, ok := v["$ref"].(string); ok {
			fn(refName(ref))
		}

		for _, item := range v {
			walkRawRefs(item, fn)
		}
	}
}

// resolve follows references to models. It returns nil when there is no such model.
func (d *document) resolve(s *schema) *schema {
	for range 10 { // a model may be a reference to another one, but not forever
		if s == nil || s.Ref == "" {
			return cmp.Or(s, anySchema)
		}

		s = d.Components.Schemas[refName(s.Ref)]
		if s == nil {
			return nil
		}
	}

	return nil
}

// descriptor follows a reference to a shared descriptor.
func (d *document) descriptor(in *descriptor) *descriptor {
	if in == nil || in.Ref == "" {
		return in
	}

	if shared := d.Components.ContentDescriptors[refName(in.Ref)]; shared != nil {
		return shared
	}

	return &descriptor{Name: refName(in.Ref), Schema: &schema{Ref: in.Ref}}
}

func (d *document) methods() map[string]method {
	result := make(map[string]method, len(d.Methods))
	for _, m := range d.Methods {
		result[m.Name] = m
	}

	return result
}

func (d *document) params(m method) map[string]*descriptor {
	result := make(map[string]*descriptor, len(m.Params))
	for i := range m.Params {
		p := d.descriptor(&m.Params[i])
		result[p.Name] = p
	}

	return result
}

func (d *document) paramNames(m method) []string {
	result := make([]string, 0, len(m.Params))
	for i := range m.Params {
		result = append(result, d.descriptor(&m.Params[i]).Name)
	}

	return result
}

// errors returns errors of a method by code. A code may have several messages.
func (d *document) errors(m method) map[int64]rpcError {
	result := make(map[int64]rpcError, len(m.Errors))
	for _, e := range m.Errors {
		if shared := d.Components.Errors[refName(e.Ref)]; shared != nil {
			e = *shared
		}

		if prev, ok := result[e.Code]; ok {
			e.Message = prev.Message + "; " + e.Message
		}

		result[e.Code] = e
	}

	return result
}

func refName(ref string) string {
	return ref[strings.LastIndex(ref, "/")+1:]
}
