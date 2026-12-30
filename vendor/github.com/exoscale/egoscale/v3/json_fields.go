package v3

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"strings"
)

// Decoded fields retain presence without changing the public scalar field types.
// shortcut: scalar literals keep legacy omission, add setters if typed zero assignment is needed.
type jsonFields struct {
	values map[string]json.RawMessage
}

func unmarshalJSONFields(data []byte, value any, previous **jsonFields) error {
	if err := json.Unmarshal(data, value); err != nil {
		return err
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	var fields map[string]json.RawMessage
	if *previous != nil {
		fields = maps.Clone((*previous).values)
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*previous = &jsonFields{values: fields}
	return nil
}

func marshalJSONFields(value any, fields *jsonFields) ([]byte, error) {
	body, err := json.Marshal(value)
	if err != nil || fields == nil {
		return body, err
	}
	var encoded map[string]json.RawMessage
	if err := json.Unmarshal(body, &encoded); err != nil {
		return nil, err
	}
	result := maps.Clone(fields.values)
	maps.Copy(result, encoded)
	v := reflect.ValueOf(value)
	for i := 0; i < v.NumField(); i++ {
		name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
		original, present := fields.values[name]
		if !present || name == "-" {
			continue
		}
		if v.Field(i).IsZero() && bytes.Equal(original, []byte("null")) {
			continue
		}
		body, err := json.Marshal(v.Field(i).Interface())
		if err != nil {
			return nil, err
		}
		result[name] = body
	}
	return json.Marshal(result)
}
