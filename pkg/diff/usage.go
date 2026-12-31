package diff

import (
	"maps"
	"slices"
)

// methodSet is a set of names of methods.
type methodSet map[string]bool

// usage tells which methods take and return a model, directly or inside of other models.
type usage struct {
	requests  map[string]methodSet
	responses map[string]methodSet
}

func newUsage(doc *document) usage {
	u := usage{
		requests:  map[string]methodSet{},
		responses: map[string]methodSet{},
	}

	for _, m := range doc.Methods {
		for _, p := range doc.params(m) {
			doc.addUsage(u.requests, m.Name, p.Schema)
		}

		if r := doc.descriptor(m.Result); r != nil {
			doc.addUsage(u.responses, m.Name, r.Schema)
		}
	}

	return u
}

// addUsage marks each model that can be reached from the schema.
func (d *document) addUsage(models map[string]methodSet, method string, s *schema) {
	s.walkRefs(func(model string) {
		if models[model][method] {
			return
		}

		if models[model] == nil {
			models[model] = methodSet{}
		}

		models[model][method] = true

		d.addUsage(models, method, d.Components.Schemas[model])
	})
}

// affected returns methods that a change of the model touches. Only methods that use the
// model in both schemas can break a client: the others are new or have changes of their own.
// When there are no such methods, it returns the new ones and no direction.
func affected(model string, oldUsage, newUsage usage) (direction, []string, []string) {
	var dir direction

	requests := common(oldUsage.requests[model], newUsage.requests[model])
	responses := common(oldUsage.responses[model], newUsage.responses[model])

	if len(requests) > 0 {
		dir |= request
	}

	if len(responses) > 0 {
		dir |= response
	}

	if dir == 0 {
		return 0, slices.Sorted(maps.Keys(newUsage.requests[model])), slices.Sorted(maps.Keys(newUsage.responses[model]))
	}

	return dir, requests, responses
}

// common returns sorted names that are in both sets.
func common(a, b methodSet) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(a)), func(name string) bool { return !b[name] })
}
