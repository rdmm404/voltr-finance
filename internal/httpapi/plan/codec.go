package plan

// The plan's own types count money in cents. This codec is the one place that
// turns them into the API's decimal strings and back, so that a field added to
// the plan is carried without another mapping. A field of type forecast.Cents,
// or an integer whose JSON name ends in "Cents", is money; the suffix is dropped.

import (
	"bytes"
	"encoding"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	apperrors "rdmm404/voltr-finance/internal/app/errors"
	"rdmm404/voltr-finance/internal/app/forecast"
)

var (
	moneyPattern  = regexp.MustCompile(`^-?[0-9]{1,10}(\.[0-9]{1,2})?$`)
	centsType     = reflect.TypeFor[forecast.Cents]()
	marshalerType = reflect.TypeFor[json.Marshaler]()
	textType      = reflect.TypeFor[encoding.TextMarshaler]()
)

func money[T ~int64](cents T) string {
	sign, v := "", int64(cents)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

func parseMoney(field, value string) (int64, error) {
	if !moneyPattern.MatchString(value) {
		return 0, apperrors.Validation(fmt.Sprintf("%s must be a number like 1234.56, without $ or commas; got %q", field, value))
	}
	whole, fraction, _ := strings.Cut(value, ".")
	cents, err := strconv.ParseInt(whole+(fraction + "00")[:2], 10, 64)
	if err != nil {
		return 0, apperrors.Internal(err)
	}
	return cents, nil
}

type field struct {
	index     []int
	name      string // in the app's JSON
	wire      string // in the API's JSON
	money     bool
	omitempty bool // omits empty lists too
	omitzero  bool
}

func fields(t reflect.Type) []field {
	var out []field
	for _, f := range reflect.VisibleFields(t) {
		name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || name == "-" || (f.Anonymous && name == "") {
			continue
		}
		if name == "" {
			name = f.Name
		}
		item := field{index: f.Index, name: name, wire: name, omitempty: strings.Contains(options, "omitempty"), omitzero: strings.Contains(options, "omitzero")}
		kind := f.Type
		if kind.Kind() == reflect.Pointer {
			kind = kind.Elem()
		}
		trimmed, suffixed := strings.CutSuffix(name, "Cents")
		if suffixed && kind.Kind() == reflect.Int64 {
			item.money, item.wire = true, trimmed
		}
		out = append(out, item)
	}
	return out
}

// opaque types write their own JSON.
func opaque(t reflect.Type) bool {
	return t.Implements(marshalerType) || t.Implements(textType)
}

// wire is value with its money as decimal strings.
func wire(value any) any { return toWire(reflect.ValueOf(value), false) }

func toWire(v reflect.Value, isMoney bool) any {
	if !v.IsValid() {
		return nil
	}
	switch {
	case v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface:
		if v.IsNil() {
			return nil
		}
		return toWire(v.Elem(), isMoney)
	case v.Type() == centsType || isMoney:
		return money(v.Int())
	case opaque(v.Type()):
		return v.Interface()
	}
	switch v.Kind() {
	case reflect.Struct:
		out := map[string]any{}
		for _, f := range fields(v.Type()) {
			x := v.FieldByIndex(f.index)
			empty := (x.Kind() == reflect.Slice || x.Kind() == reflect.Map) && x.Len() == 0
			// An empty list under omitzero means something: it is kept.
			if (f.omitzero && x.IsZero()) || (f.omitempty && (x.IsZero() || empty)) {
				continue
			}
			out[f.wire] = toWire(x, f.money)
		}
		return out
	case reflect.Slice:
		out := make([]any, v.Len())
		for i := range out {
			out[i] = toWire(v.Index(i), false)
		}
		return out
	case reflect.Map:
		out := map[string]any{}
		for _, key := range v.MapKeys() {
			out[fmt.Sprint(key.Interface())] = toWire(v.MapIndex(key), false)
		}
		return out
	}
	return v.Interface()
}

// unwire reads API JSON into target, refusing fields it does not have.
func unwire(data []byte, target any) error {
	var raw any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&raw); err != nil {
		return apperrors.Validation("that is not valid JSON: " + err.Error())
	}
	raw, err := fromWire(raw, reflect.TypeOf(target).Elem(), false, "")
	if err != nil {
		return err
	}
	converted, err := json.Marshal(raw)
	if err != nil {
		return apperrors.Internal(err)
	}
	decoder = json.NewDecoder(bytes.NewReader(converted))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return apperrors.Validation(strings.TrimPrefix(err.Error(), "json: "))
	}
	return nil
}

func fromWire(raw any, t reflect.Type, isMoney bool, path string) (any, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if raw == nil {
		return nil, nil
	}
	if t == centsType || isMoney {
		text, ok := raw.(string)
		if !ok {
			return nil, apperrors.Validation(fmt.Sprintf("%s must be money in quotes, like \"1234.56\"", path))
		}
		return parseMoney(path, text)
	}
	switch value := raw.(type) {
	case map[string]any:
		out := map[string]any{}
		switch t.Kind() {
		case reflect.Struct:
			known := map[string]field{}
			for _, f := range fields(t) {
				known[f.wire] = f
			}
			for key, item := range value {
				f, ok := known[key]
				if !ok {
					return nil, apperrors.Validation(fmt.Sprintf("there is no field %q in %s", key, or(path, "the request")))
				}
				converted, err := fromWire(item, t.FieldByIndex(f.index).Type, f.money, join(path, key))
				if err != nil {
					return nil, err
				}
				out[f.name] = converted
			}
		case reflect.Map:
			for key, item := range value {
				converted, err := fromWire(item, t.Elem(), false, join(path, key))
				if err != nil {
					return nil, err
				}
				out[key] = converted
			}
		default:
			return raw, nil
		}
		return out, nil
	case []any:
		if t.Kind() != reflect.Slice {
			return raw, nil
		}
		out := make([]any, len(value))
		for i, item := range value {
			converted, err := fromWire(item, t.Elem(), false, fmt.Sprintf("%s[%d]", path, i))
			if err != nil {
				return nil, err
			}
			out[i] = converted
		}
		return out, nil
	}
	return raw, nil
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func or(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
