package manifest

import "github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"

// OrderedStrings is a string→string map that keeps insertion order (root scripts).
type OrderedStrings struct {
	Keys   []string
	Values map[string]string
}

// Set assigns key, appending it when new.
func (o *OrderedStrings) Set(key, value string) {
	if o.Values == nil {
		o.Values = map[string]string{}
	}
	if _, ok := o.Values[key]; !ok {
		o.Keys = append(o.Keys, key)
	}
	o.Values[key] = value
}

// Get returns the value for key.
func (o *OrderedStrings) Get(key string) (string, bool) {
	v, ok := o.Values[key]
	return v, ok
}

// Object converts to an ordered JSON object.
func (o *OrderedStrings) Object() *jsonx.Object {
	out := jsonx.NewObject()
	for _, k := range o.Keys {
		out.Set(k, o.Values[k])
	}
	return out
}

// JSONValue implements jsonx.Valuer so the map serializes in insertion order.
func (o *OrderedStrings) JSONValue() any { return o.Object() }
