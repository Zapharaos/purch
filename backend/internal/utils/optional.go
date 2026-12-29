package utils

import "encoding/json"

// Optional is a JSON field wrapper that distinguishes three states: absent from
// the payload (Present == false), explicitly null, and set to a value. It is used
// for PATCH payloads where omitting a field must be distinguishable from clearing
// it back to null.
//
// encoding/json only invokes UnmarshalJSON when the key is present, so an omitted
// field leaves Present false. An explicit JSON null decodes into the zero value of
// T with Present true — e.g. a nil pointer, which the persistence layer maps to a
// SQL NULL to clear a nullable column.
type Optional[T any] struct {
	Present bool
	Value   T
}

// UnmarshalJSON implements json.Unmarshaler.
func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	o.Present = true
	return json.Unmarshal(data, &o.Value)
}
