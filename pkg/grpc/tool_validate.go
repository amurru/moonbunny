package grpc

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type toolSchema struct {
	Required   []string                  `json:"required"`
	Properties map[string]toolSchemaProp `json:"properties"`
}

type toolSchemaProp struct {
	Type      string   `json:"type"`
	Enum      []string `json:"enum"`
	Pattern   string   `json:"pattern"`
	MinLength *int     `json:"minLength"`
	MaxLength *int     `json:"maxLength"`
}

func validateToolInput(inputSchema string, args map[string]string) error {
	if inputSchema == "" {
		return nil
	}

	var schema toolSchema
	if err := json.Unmarshal([]byte(inputSchema), &schema); err != nil {
		return nil
	}

	for _, name := range schema.Required {
		if _, ok := args[name]; !ok {
			return fmt.Errorf("missing required argument: %s", name)
		}
	}

	if schema.Properties == nil {
		return nil
	}

	for key, val := range args {
		prop, ok := schema.Properties[key]
		if !ok {
			continue
		}

		if len(prop.Enum) > 0 {
			found := false
			for _, e := range prop.Enum {
				if val == e {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("invalid value for %s: must be one of [%s]", key, strings.Join(prop.Enum, ", "))
			}
		}

		if prop.Pattern != "" {
			re, err := regexp.Compile(prop.Pattern)
			if err != nil {
				return nil
			}
			if !re.MatchString(val) {
				return fmt.Errorf("invalid format for %s: does not match pattern %s", key, prop.Pattern)
			}
		}

		if prop.MinLength != nil && len(val) < *prop.MinLength {
			return fmt.Errorf("%s must be at least %d characters", key, *prop.MinLength)
		}

		if prop.MaxLength != nil && len(val) > *prop.MaxLength {
			return fmt.Errorf("%s must be at most %d characters", key, *prop.MaxLength)
		}
	}

	return nil
}
