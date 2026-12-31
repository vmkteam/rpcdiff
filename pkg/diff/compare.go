package diff

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strconv"
)

// How a client passes arguments. OpenRPC allows both ways by default.
const (
	paramStructureEither     = "either"
	paramStructureByName     = "by-name"
	paramStructureByPosition = "by-position"
)

// direction tells who sends the data. A model may go both ways.
type direction uint8

const (
	request  direction = 1 << iota // a client sends it: the new server must accept old data
	response                       // a client reads it: the old client must accept new data
)

func (d direction) has(other direction) bool { return d&other != 0 }

type differ struct {
	old, new *document
	changes  []Change
	seen     map[[2]*schema]bool // pairs that are already compared by typeLevel
}

// text is a text for people: a change of it does not touch clients.
type text struct {
	attr     string
	old, new string
}

func compareDocuments(oldDoc, newDoc *document, opts Options) []Change {
	d := &differ{old: oldDoc, new: newDoc, changes: []Change{}}

	if oldDoc.OpenRPC != newDoc.OpenRPC {
		d.changed(Change{Object: ObjectOpenRPC}, "version", NonBreaking, oldDoc.OpenRPC, newDoc.OpenRPC)
	}

	if opts.CompareMeta {
		d.compareKeywords(Change{Object: ObjectInfo}, oldDoc.Info, newDoc.Info)

		if !reflect.DeepEqual(oldDoc.Servers, newDoc.Servers) {
			d.changed(Change{Object: ObjectServers}, "list", NonBreaking, oldDoc.Servers, newDoc.Servers)
		}
	}

	d.compareMethods()
	d.compareModels()

	return d.changes
}

func (d *differ) add(c Change, action Action, level Level) {
	c.Action, c.Level = action, level
	d.changes = append(d.changes, c)
}

func (d *differ) changed(at Change, attr string, level Level, oldValue, newValue any) {
	at.Attr, at.Old, at.New = attr, oldValue, newValue
	d.add(at, Changed, level)
}

// compareTexts adds changes of texts. Generators repeat one text in several places of an
// object, such a change is added once.
func (d *differ) compareTexts(at Change, texts ...text) {
	seen := map[[2]string]bool{}

	for _, t := range texts {
		change := [2]string{t.old, t.new}
		if t.old != t.new && !seen[change] {
			d.changed(at, t.attr, NonBreaking, t.old, t.new)
		}

		seen[change] = true
	}
}

// compareKeywords compares keywords that have no rules of their own.
func (d *differ) compareKeywords(at Change, oldValues, newValues map[string]any) {
	for _, key := range changedKeys(oldValues, newValues) {
		d.changed(at, key, keywordLevel(at.dir, key), oldValues[key], newValues[key])
	}
}

func (d *differ) compareMethods() {
	oldMethods, newMethods := d.old.methods(), d.new.methods()

	for _, name := range unionKeys(oldMethods, newMethods) {
		at := Change{Object: ObjectMethod, Method: name}
		oldMethod, inOld := oldMethods[name]
		newMethod, inNew := newMethods[name]

		switch {
		case !inOld:
			d.add(at, Added, NonBreaking)
		case !inNew:
			d.add(at, Removed, Breaking)
		default:
			d.compareMethod(at, oldMethod, newMethod)
		}
	}
}

func (d *differ) compareMethod(at Change, oldMethod, newMethod method) {
	d.compareTexts(at,
		text{AttrSummary, oldMethod.Summary, newMethod.Summary},
		text{AttrDescription, oldMethod.Description, newMethod.Description},
	)

	if oldMethod.Deprecated != newMethod.Deprecated {
		d.changed(at, AttrDeprecated, NonBreaking, oldMethod.Deprecated, newMethod.Deprecated)
	}

	d.compareParamStructure(at, oldMethod, newMethod)
	d.compareParamOrder(at, oldMethod, newMethod)
	d.compareParams(at, d.old.params(oldMethod), d.new.params(newMethod))
	d.compareResult(at, d.old.descriptor(oldMethod.Result), d.new.descriptor(newMethod.Result))
	d.compareErrors(at, d.old.errors(oldMethod), d.new.errors(newMethod))
}

func (d *differ) compareParamStructure(at Change, oldMethod, newMethod method) {
	oldValue := cmp.Or(oldMethod.ParamStructure, paramStructureEither)
	newValue := cmp.Or(newMethod.ParamStructure, paramStructureEither)

	// Without arguments there is nothing to pass by name or by position.
	if oldValue == newValue || len(oldMethod.Params) == 0 || len(newMethod.Params) == 0 {
		return
	}

	level := Breaking
	if newValue == paramStructureEither {
		level = NonBreaking
	} else if oldValue == paramStructureEither {
		level = Dangerous
	}

	d.changed(at, AttrParamStructure, level, oldValue, newValue)
}

// compareParamOrder: a client that passes arguments by position sends them in the old order.
func (d *differ) compareParamOrder(at Change, oldMethod, newMethod method) {
	if oldMethod.ParamStructure == paramStructureByName || newMethod.ParamStructure == paramStructureByName {
		return
	}

	oldNames, newNames := d.old.paramNames(oldMethod), d.new.paramNames(newMethod)

	common := min(len(oldNames), len(newNames)) // arguments at the end do not move the others
	if slices.Equal(oldNames[:common], newNames[:common]) {
		return
	}

	level := Dangerous // some clients pass arguments by name
	if oldMethod.ParamStructure == paramStructureByPosition {
		level = Breaking
	}

	d.changed(at, AttrParamOrder, level, oldNames, newNames)
}

func (d *differ) compareParams(at Change, oldParams, newParams map[string]*descriptor) {
	at.Object, at.dir = ObjectParam, request

	for _, name := range unionKeys(oldParams, newParams) {
		at := at
		at.Name = name
		oldParam, inOld := oldParams[name]
		newParam, inNew := newParams[name]

		switch {
		case !inOld:
			at.Required, at.New = newParam.Required, newParam.Schema.String()
			d.add(at, Added, addedLevel(at.dir, newParam.Required))
		case !inNew:
			at.Required, at.Old = oldParam.Required, oldParam.Schema.String()
			d.add(at, Removed, removedLevel(at.dir, oldParam.Required))
		default:
			d.compareDescriptors(at, oldParam, newParam)
		}
	}
}

func (d *differ) compareResult(at Change, oldResult, newResult *descriptor) {
	at.Object, at.dir = ObjectResult, response

	switch hadValue, hasValue := oldResult.hasValue(), newResult.hasValue(); {
	case !hadValue && hasValue:
		at.New = newResult.Schema.String()
		d.add(at, Added, NonBreaking)
	case hadValue && !hasValue:
		at.Old = oldResult.Schema.String()
		d.add(at, Removed, Breaking)
	case oldResult != nil && newResult != nil:
		d.compareDescriptors(at, oldResult, newResult)
	}
}

func (d *differ) compareDescriptors(at Change, oldDesc, newDesc *descriptor) {
	if oldDesc.Required != newDesc.Required {
		d.changed(at, AttrRequired, requiredLevel(at.dir, newDesc.Required), oldDesc.Required, newDesc.Required)
	}

	if oldDesc.Deprecated != newDesc.Deprecated {
		d.changed(at, AttrDeprecated, NonBreaking, oldDesc.Deprecated, newDesc.Deprecated)
	}

	d.compareSchemas(at, oldDesc.Schema, newDesc.Schema,
		text{AttrSummary, oldDesc.Summary, newDesc.Summary},
		text{AttrDescription, oldDesc.Description, newDesc.Description},
	)
}

func (d *differ) compareErrors(at Change, oldErrors, newErrors map[int64]rpcError) {
	at.Object = ObjectError

	for _, code := range unionKeys(oldErrors, newErrors) {
		at := at
		at.Name = strconv.FormatInt(code, 10)
		oldError, inOld := oldErrors[code]
		newError, inNew := newErrors[code]

		switch {
		case !inOld:
			at.New = newError.Message
			d.add(at, Added, NonBreaking)
		case !inNew:
			at.Old = oldError.Message
			d.add(at, Removed, NonBreaking)
		default:
			d.compareTexts(at, text{AttrMessage, oldError.Message, newError.Message})

			if !reflect.DeepEqual(oldError.Data, newError.Data) {
				d.changed(at, AttrData, NonBreaking, oldError.Data, newError.Data)
			}
		}
	}
}

func (d *differ) compareModels() {
	oldModels, newModels := d.old.Components.Schemas, d.new.Components.Schemas
	oldUsage, newUsage := newUsage(d.old), newUsage(d.new)

	for _, name := range unionKeys(oldModels, newModels) {
		at := Change{Object: ObjectModel, Model: name}
		oldModel, inOld := oldModels[name]
		newModel, inNew := newModels[name]

		switch {
		case !inOld:
			d.add(at, Added, NonBreaking)
		case !inNew:
			d.add(at, Removed, NonBreaking) // methods that used it have changes of their own
		default:
			at.dir, at.Requests, at.Responses = affected(name, oldUsage, newUsage)
			d.compareSchemas(at, oldModel, newModel)
		}
	}
}

// compareSchemas compares two schemas at one place and texts of that place. Another type has
// another description, so the texts matter only for the same type.
func (d *differ) compareSchemas(at Change, oldSchema, newSchema *schema, texts ...text) {
	if oldType, newType := oldSchema.String(), newSchema.String(); oldType != newType {
		d.changed(at, AttrType, d.typeLevel(at.dir, oldSchema, newSchema), oldType, newType)
		return
	}

	oldSchema, newSchema = cmp.Or(oldSchema, anySchema), cmp.Or(newSchema, anySchema)
	d.compareTexts(at, append(texts, text{AttrDescription, oldSchema.Description, newSchema.Description})...)

	if oldSchema.Ref == "" { // models are compared on their own
		d.compareContent(at, oldSchema, newSchema)
	}
}

// compareContent compares everything inside of two schemas, references are resolved already.
func (d *differ) compareContent(at Change, oldSchema, newSchema *schema) {
	if !sameValues(oldSchema.Enum, newSchema.Enum) {
		d.changed(at, AttrEnum, enumLevel(at.dir, oldSchema.Enum, newSchema.Enum), enumValue(oldSchema.Enum), enumValue(newSchema.Enum))
	}

	d.compareKeywords(at, oldSchema.Rest, newSchema.Rest)
	d.compareProperties(at, oldSchema, newSchema)

	if oldSchema.Items != nil || newSchema.Items != nil {
		at := at
		at.Name += "[]"
		d.compareSchemas(at, oldSchema.Items, newSchema.Items)
	}

	if oldSchema.Values != nil || newSchema.Values != nil {
		at := at
		at.Name += "{}"
		d.compareSchemas(at, oldSchema.Values, newSchema.Values)
	}
}

func (d *differ) compareProperties(at Change, oldSchema, newSchema *schema) {
	prefix := at.Name
	if at.Object == ObjectResult {
		prefix = "result" + prefix
	}

	if prefix != "" {
		prefix += "."
	}

	at.Object = ObjectField

	for _, name := range unionKeys(oldSchema.Properties, newSchema.Properties) {
		at := at
		at.Name = prefix + name
		oldProp, inOld := oldSchema.Properties[name]
		newProp, inNew := newSchema.Properties[name]
		wasRequired, isRequired := oldSchema.isRequired(name), newSchema.isRequired(name)

		switch {
		case !inOld:
			at.Required, at.New = isRequired, newProp.String()
			d.add(at, Added, addedLevel(at.dir, isRequired))
		case !inNew:
			at.Required, at.Old = wasRequired, oldProp.String()
			d.add(at, Removed, removedLevel(at.dir, wasRequired))
		default:
			if wasRequired != isRequired {
				d.changed(at, AttrRequired, requiredLevel(at.dir, isRequired), wasRequired, isRequired)
			}

			d.compareSchemas(at, oldProp, newProp)
		}
	}
}

// typeLevel tells how bad it is to replace one type with another. Types are compared by
// content: another name of the same model breaks nothing.
func (d *differ) typeLevel(dir direction, oldSchema, newSchema *schema) Level {
	if dir == 0 {
		return NonBreaking
	}

	oldType, newType := d.old.resolve(oldSchema), d.new.resolve(newSchema)
	if oldType == nil || newType == nil {
		return Breaking
	}

	if dir.has(request) && !accepts(newType.kinds(), oldType.kinds()) ||
		dir.has(response) && !accepts(oldType.kinds(), newType.kinds()) {
		return Breaking
	}

	content := &differ{old: d.old, new: d.new, seen: d.seen}
	if content.seen == nil {
		content.seen = map[[2]*schema]bool{}
	}

	// A recursive model leads to the same pair again, its level is already being counted.
	pair := [2]*schema{oldType, newType}
	if content.seen[pair] {
		return NonBreaking
	}

	content.seen[pair] = true
	content.compareContent(Change{dir: dir}, oldType, newType)

	level := NonBreaking
	for _, c := range content.changes {
		level = max(level, c.Level)
	}

	return level
}

// addedLevel: an old client does not send a new required value.
func addedLevel(dir direction, required bool) Level {
	if dir.has(request) && required {
		return Breaking
	}

	return NonBreaking
}

// removedLevel: an old client reads a value that is not there anymore.
func removedLevel(dir direction, required bool) Level {
	switch {
	case !dir.has(response):
		return NonBreaking
	case required:
		return Breaking
	}

	return Dangerous
}

func requiredLevel(dir direction, isRequired bool) Level {
	switch {
	case isRequired && dir.has(request):
		return Breaking
	case !isRequired && dir.has(response):
		return Dangerous
	}

	return NonBreaking
}

func enumLevel(dir direction, oldEnum, newEnum []any) Level {
	switch {
	case dir.has(request) && !coversValues(newEnum, oldEnum):
		return Breaking
	case dir.has(response) && !coversValues(oldEnum, newEnum):
		return Dangerous
	}

	return NonBreaking
}

// enumValue returns nil when there is no enum: a nil slice would be null in JSON.
func enumValue(enum []any) any {
	if len(enum) == 0 {
		return nil
	}

	return enum
}

// keywordLevel: a set of types may become wider or narrower, there is no way to tell.
// Items are here only when they are a list of schemas.
func keywordLevel(dir direction, keyword string) Level {
	switch keyword {
	case "allOf", "anyOf", "oneOf", "not", "const", "items":
		if dir != 0 {
			return Dangerous
		}
	}

	return NonBreaking
}

// accepts reports whether a reader of the types can read a value of every type of values.
func accepts(reader, values []string) bool {
	if len(reader) == 0 {
		return true
	}

	if len(values) == 0 {
		return false
	}

	for _, v := range values {
		if !slices.Contains(reader, v) && (v != typeInteger || !slices.Contains(reader, typeNumber)) {
			return false
		}
	}

	return true
}

// coversValues reports whether each of the values is allowed. An empty enum allows everything.
func coversValues(allowed, values []any) bool {
	if len(allowed) == 0 {
		return true
	}

	return len(values) > 0 && len(missingValues(values, allowed)) == 0
}

func sameValues(a, b []any) bool {
	return reflect.DeepEqual(a, b) || len(missingValues(a, b)) == 0 && len(missingValues(b, a)) == 0
}

// missingValues returns values that are not in the list.
func missingValues(values, list []any) []any {
	var result []any

	for _, v := range values {
		if !slices.ContainsFunc(list, func(item any) bool { return reflect.DeepEqual(item, v) }) {
			result = append(result, v)
		}
	}

	return result
}

func changedKeys(a, b map[string]any) []string {
	return slices.DeleteFunc(unionKeys(a, b), func(key string) bool { return reflect.DeepEqual(a[key], b[key]) })
}

func unionKeys[K cmp.Ordered, V any](a, b map[K]V) []K {
	keys := slices.AppendSeq(slices.Collect(maps.Keys(a)), maps.Keys(b))
	slices.Sort(keys)

	return slices.Compact(keys)
}
