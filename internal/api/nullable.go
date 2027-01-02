package api

import (
	"bytes"
	"encoding/json"
)

// Nullable represents a tri-state JSON patch field:
//   - unset (Set == false): omitted in JSON, meaning leave unchanged
//   - null (Set == true, Value == nil): encoded as JSON null, meaning clear
//   - value (Set == true, Value != nil): encoded as JSON value, meaning set
type Nullable[T any] struct {
	Set   bool
	Value *T
}

func Null[T any]() Nullable[T]    { return Nullable[T]{Set: true} }
func Some[T any](v T) Nullable[T] { return Nullable[T]{Set: true, Value: &v} }

func (n Nullable[T]) IsZero() bool { return !n.Set }

func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	if !n.Set || n.Value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*n.Value)
}

func (n *Nullable[T]) UnmarshalJSON(data []byte) error {
	n.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		n.Value = nil
		return nil
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	n.Value = &value
	return nil
}
