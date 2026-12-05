// Package jsonx reads and writes JSON the way the TypeScript CLI did with
// JSON.parse / JSON.stringify(v, null, 2): object keys keep their insertion order, and the
// output is byte-identical. encoding/json cannot do either. Maps come out sorted, and it
// escapes <, >, & and U+2028/U+2029, which JS leaves alone. Generated repos are checked
// by `oxfmt --check` and diffed against upstream, so key order and escaping are
// user-visible.
package jsonx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Object is a JSON object that remembers key insertion order. The zero value is not
// usable; create one with NewObject or O.
type Object struct {
	keys []string
	vals map[string]any
}

// NewObject returns an empty ordered object.
func NewObject() *Object {
	return &Object{vals: map[string]any{}}
}

// O builds an object from alternating key/value arguments: O("a", 1, "b", true).
// It panics on an odd argument count or a non-string key, which is a programming error.
func O(kv ...any) *Object {
	if len(kv)%2 != 0 {
		panic("jsonx.O: odd number of arguments")
	}
	o := NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			panic(fmt.Sprintf("jsonx.O: key %v is not a string", kv[i]))
		}
		o.Set(k, kv[i+1])
	}
	return o
}

// Set assigns key. A new key is appended; an existing key keeps its position, as in JS.
func (o *Object) Set(key string, value any) *Object {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = value
	return o
}

// SetIfAbsent assigns key only when it is missing (JS `obj[key] ??= value` for non-null).
func (o *Object) SetIfAbsent(key string, value any) {
	if v, ok := o.vals[key]; !ok || v == nil {
		o.Set(key, value)
	}
}

// Get returns the value for key and whether it exists.
func (o *Object) Get(key string) (any, bool) {
	v, ok := o.vals[key]
	return v, ok
}

// Has reports whether key exists.
func (o *Object) Has(key string) bool {
	_, ok := o.vals[key]
	return ok
}

// Delete removes key, preserving the order of the rest.
func (o *Object) Delete(key string) {
	if _, ok := o.vals[key]; !ok {
		return
	}
	delete(o.vals, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
}

// Keys returns the keys in insertion order (a copy, safe to range while mutating).
func (o *Object) Keys() []string {
	return append([]string(nil), o.keys...)
}

// Len returns the number of keys.
func (o *Object) Len() int { return len(o.keys) }

// Obj returns the nested object at key, or nil when absent or not an object.
func (o *Object) Obj(key string) *Object {
	v, _ := o.vals[key].(*Object)
	return v
}

// EnsureObj returns the nested object at key, creating it when missing or not an object.
func (o *Object) EnsureObj(key string) *Object {
	if v := o.Obj(key); v != nil {
		return v
	}
	v := NewObject()
	o.Set(key, v)
	return v
}

// Str returns the string at key, or "" when absent or not a string.
func (o *Object) Str(key string) string {
	v, _ := o.vals[key].(string)
	return v
}

// Merge copies every key of src onto o, in src's order (JS `{...o, ...src}` in place).
func (o *Object) Merge(src *Object) *Object {
	if src == nil {
		return o
	}
	for _, k := range src.keys {
		o.Set(k, src.vals[k])
	}
	return o
}

// Clone returns a deep copy.
func (o *Object) Clone() *Object {
	c := NewObject()
	for _, k := range o.keys {
		c.Set(k, cloneValue(o.vals[k]))
	}
	return c
}

func cloneValue(v any) any {
	switch t := v.(type) {
	case *Object:
		return t.Clone()
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = cloneValue(e)
		}
		return out
	default:
		return v
	}
}

// MarshalJSON lets an *Object nested inside encoding/json values still keep its order.
func (o *Object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	if err := encode(&b, reflect.ValueOf(o), "", ""); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Parse decodes JSON text. Objects become *Object, arrays []any, numbers json.Number (so
// their text survives a round trip), plus string, bool and nil.
func Parse(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("jsonx: trailing data after JSON value")
	}
	return v, nil
}

// ParseObject decodes JSON text whose top level must be an object.
func ParseObject(data []byte) (*Object, error) {
	v, err := Parse(data)
	if err != nil {
		return nil, err
	}
	o, ok := v.(*Object)
	if !ok {
		return nil, errors.New("jsonx: top-level JSON value is not an object")
	}
	return o, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			o := NewObject()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := kt.(string)
				if !ok {
					return nil, fmt.Errorf("jsonx: object key %v is not a string", kt)
				}
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(key, val)
			}
			if _, err := dec.Token(); err != nil { // closing }
				return nil, err
			}
			return o, nil
		case '[':
			arr := []any{}
			for dec.More() {
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, val)
			}
			if _, err := dec.Token(); err != nil { // closing ]
				return nil, err
			}
			return arr, nil
		}
		return nil, fmt.Errorf("jsonx: unexpected delimiter %v", t)
	default:
		return tok, nil
	}
}

// Stringify renders v like JSON.stringify(v, null, 2), without a trailing newline.
// Supported: nil, bool, strings, integer and float kinds, json.Number, *Object, slices,
// arrays, maps with string keys (sorted, so prefer *Object where order matters), and
// structs (exported fields in declaration order, honouring `json:"name,omitempty"` and
// `json:"-"`). Nil pointers, slices and maps render as null, as undefined-less JS would.
func Stringify(v any) (string, error) {
	var b strings.Builder
	if err := encode(&b, reflect.ValueOf(v), "", "  "); err != nil {
		return "", err
	}
	return b.String(), nil
}

// MustStringify is Stringify for values built in code, where failure is a bug.
func MustStringify(v any) string {
	s, err := Stringify(v)
	if err != nil {
		panic(err)
	}
	return s
}

type writer interface {
	WriteString(string) (int, error)
	WriteByte(byte) error
}

// Valuer lets a type choose its JSON form (e.g. an ordered map rendered as an object).
type Valuer interface{ JSONValue() any }

var objectType = reflect.TypeOf((*Object)(nil))
var valuerType = reflect.TypeOf((*Valuer)(nil)).Elem()
var numberType = reflect.TypeOf(json.Number(""))

func encode(w writer, v reflect.Value, indent, step string) error {
	if !v.IsValid() {
		_, _ = w.WriteString("null")
		return nil
	}
	if v.Type() == objectType {
		if v.IsNil() {
			_, _ = w.WriteString("null")
			return nil
		}
		return encodeObject(w, v.Interface().(*Object), indent, step)
	}
	if v.Type().Implements(valuerType) && (v.Kind() != reflect.Pointer || !v.IsNil()) {
		return encode(w, reflect.ValueOf(v.Interface().(Valuer).JSONValue()), indent, step)
	}
	if v.Type() == numberType {
		_, _ = w.WriteString(jsNumberText(v.String()))
		return nil
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			_, _ = w.WriteString("null")
			return nil
		}
		return encode(w, v.Elem(), indent, step)
	case reflect.Bool:
		_, _ = w.WriteString(strconv.FormatBool(v.Bool()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		_, _ = w.WriteString(strconv.FormatInt(v.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		_, _ = w.WriteString(strconv.FormatUint(v.Uint(), 10))
	case reflect.Float32, reflect.Float64:
		_, _ = w.WriteString(jsNumber(v.Float()))
	case reflect.String:
		writeString(w, v.String())
	case reflect.Slice:
		if v.IsNil() {
			_, _ = w.WriteString("null")
			return nil
		}
		return encodeArray(w, v, indent, step)
	case reflect.Array:
		return encodeArray(w, v, indent, step)
	case reflect.Map:
		if v.IsNil() {
			_, _ = w.WriteString("null")
			return nil
		}
		if v.Type().Key().Kind() != reflect.String {
			return fmt.Errorf("jsonx: unsupported map key type %s", v.Type().Key())
		}
		keys := make([]string, 0, v.Len())
		for _, k := range v.MapKeys() {
			keys = append(keys, k.String())
		}
		sort.Strings(keys)
		o := NewObject()
		for _, k := range keys {
			o.Set(k, v.MapIndex(reflect.ValueOf(k).Convert(v.Type().Key())).Interface())
		}
		return encodeObject(w, o, indent, step)
	case reflect.Struct:
		return encodeStruct(w, v, indent, step)
	default:
		return fmt.Errorf("jsonx: unsupported type %s", v.Type())
	}
	return nil
}

// jsNumberText renders parsed number text as JSON.stringify(JSON.parse(text)) does. JS
// keeps only the float64, so the source spelling is lost: 1.0 → 1, 1e3 → 1000, -0 → 0,
// 1e400 → null, and integers past 2^53 round.
func jsNumberText(text string) string {
	f, err := strconv.ParseFloat(text, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return text // not number syntax; only a hand-built json.Number can get here
	}
	return jsNumber(f)
}

// jsNumber formats f like JS Number.prototype.toString (which JSON.stringify uses):
// the shortest round-tripping digits, in plain notation for 1e-6 <= |f| < 1e21 and
// exponent notation (1e+21, 1.5e-7) outside it. NaN and ±Infinity become null.
func jsNumber(f float64) string {
	switch {
	case math.IsNaN(f) || math.IsInf(f, 0):
		return "null"
	case f == 0:
		return "0" // also -0
	}
	if abs := math.Abs(f); abs >= 1e-6 && abs < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	// Go pads the exponent to two digits (1e-07); JS does not (1e-7).
	mantissa, exp, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e")
	return mantissa + "e" + exp[:1] + strings.TrimLeft(exp[1:], "0")
}

func encodeArray(w writer, v reflect.Value, indent, step string) error {
	if v.Len() == 0 {
		_, _ = w.WriteString("[]")
		return nil
	}
	inner := indent + step
	_ = w.WriteByte('[')
	for i := 0; i < v.Len(); i++ {
		if i > 0 {
			_ = w.WriteByte(',')
		}
		newline(w, inner, step)
		if err := encode(w, v.Index(i), inner, step); err != nil {
			return err
		}
	}
	newline(w, indent, step)
	_ = w.WriteByte(']')
	return nil
}

func encodeObject(w writer, o *Object, indent, step string) error {
	if len(o.keys) == 0 {
		_, _ = w.WriteString("{}")
		return nil
	}
	inner := indent + step
	_ = w.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			_ = w.WriteByte(',')
		}
		newline(w, inner, step)
		writeString(w, k)
		_ = w.WriteByte(':')
		if step != "" {
			_ = w.WriteByte(' ')
		}
		if err := encode(w, reflect.ValueOf(o.vals[k]), inner, step); err != nil {
			return err
		}
	}
	newline(w, indent, step)
	_ = w.WriteByte('}')
	return nil
}

func encodeStruct(w writer, v reflect.Value, indent, step string) error {
	o := NewObject()
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, omitEmpty := f.Name, false
		if tag, ok := f.Tag.Lookup("json"); ok {
			if tag == "-" {
				continue
			}
			parts := strings.Split(tag, ",")
			if parts[0] != "" {
				name = parts[0]
			}
			for _, p := range parts[1:] {
				if p == "omitempty" {
					omitEmpty = true
				}
			}
		}
		fv := v.Field(i)
		if omitEmpty && isEmpty(fv) {
			continue
		}
		o.Set(name, fv.Interface())
	}
	return encodeObject(w, o, indent, step)
}

func isEmpty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		return v.IsNil()
	case reflect.Slice, reflect.Map, reflect.String, reflect.Array:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	}
	return false
}

func newline(w writer, indent, step string) {
	if step == "" {
		return
	}
	_ = w.WriteByte('\n')
	_, _ = w.WriteString(indent)
}

// writeString quotes s exactly as JSON.stringify does: escape ", \ and C0 controls (with
// the short forms for \b \f \n \r \t), and nothing else, so U+2028, <, > and & pass through.
func writeString(w writer, s string) {
	_ = w.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch c {
			case '"':
				_, _ = w.WriteString(`\"`)
			case '\\':
				_, _ = w.WriteString(`\\`)
			case '\b':
				_, _ = w.WriteString(`\b`)
			case '\f':
				_, _ = w.WriteString(`\f`)
			case '\n':
				_, _ = w.WriteString(`\n`)
			case '\r':
				_, _ = w.WriteString(`\r`)
			case '\t':
				_, _ = w.WriteString(`\t`)
			default:
				if c < 0x20 {
					_, _ = w.WriteString(fmt.Sprintf(`\u%04x`, c))
				} else {
					_ = w.WriteByte(c)
				}
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			// Invalid UTF-8 cannot come from a JS string; emit the replacement character.
			_, _ = w.WriteString("�")
		} else {
			_, _ = w.WriteString(s[i : i+size])
		}
		i += size
	}
	_ = w.WriteByte('"')
}
