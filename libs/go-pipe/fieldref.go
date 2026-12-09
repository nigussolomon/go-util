package gopipe

import (
	"encoding/json"
	"fmt"

	"gopkg.in/yaml.v3"
)

// FieldRef holds one or more field names. It unmarshals from a YAML/JSON scalar
// ("id") or a sequence (["first", "last"]), so existing single-field definitions
// keep working while N:1 mappings become possible.
type FieldRef []string

func (r *FieldRef) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		var s string
		if err := node.Decode(&s); err != nil {
			return err
		}
		if s == "" {
			*r = nil
		} else {
			*r = FieldRef{s}
		}
		return nil
	case yaml.SequenceNode:
		var items []string
		if err := node.Decode(&items); err != nil {
			return err
		}
		*r = FieldRef(items)
		return nil
	default:
		return fmt.Errorf("field ref must be a string or a list")
	}
}

func (r *FieldRef) UnmarshalJSON(data []byte) error {
	if string(data) == "null" || len(data) == 0 {
		*r = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		if s == "" {
			*r = nil
		} else {
			*r = FieldRef{s}
		}
		return nil
	}
	var items []string
	if err := json.Unmarshal(data, &items); err != nil {
		return fmt.Errorf("field ref must be a string or a list")
	}
	*r = FieldRef(items)
	return nil
}

func (r FieldRef) MarshalJSON() ([]byte, error) {
	if len(r) == 0 {
		return []byte("[]"), nil
	}
	if len(r) == 1 {
		return json.Marshal(r[0])
	}
	return json.Marshal([]string(r))
}

func (r FieldRef) MarshalYAML() (any, error) {
	if len(r) == 1 {
		return r[0], nil
	}
	return []string(r), nil
}

func (r FieldRef) First() string {
	if len(r) == 0 {
		return ""
	}
	return r[0]
}
