package config

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
)

// DefaultConfigPath is the config file xiaotu reads/writes when no override is
// set.
const DefaultConfigPath = "moonbunny.json"

// ConfigPath returns the active config file path, honoring the MOONBUNNY_CONFIG
// environment override.
func ConfigPath() string {
	if p := strings.TrimSpace(os.Getenv("MOONBUNNY_CONFIG")); p != "" {
		return p
	}
	return DefaultConfigPath
}

// LoadFile reads a JSON config file. A missing file yields DefaultConfig rather
// than an error, so `xiaotu set` works before any file exists.
func LoadFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultConfig(), nil
		}
		return nil, fmt.Errorf("read config file: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config file: %w", err)
	}
	return &cfg, nil
}

// SaveFile writes a config as pretty-printed JSON.
func SaveFile(path string, cfg *Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("write config file: %w", err)
	}
	return nil
}

// SetKey assigns a string value to a dotted config path (e.g. "grpc.port"). It
// allocates nil pointer sub-structs as needed.
func SetKey(cfg *Config, key, value string) error {
	if cfg == nil {
		return fmt.Errorf("config is nil")
	}
	parts := strings.Split(strings.TrimSpace(key), ".")
	if len(parts) == 0 || parts[0] == "" {
		return fmt.Errorf("empty key")
	}
	return setPath(reflect.ValueOf(cfg).Elem(), parts, strings.TrimSpace(value))
}

// GetKey returns the string representation of a dotted config path.
func GetKey(cfg *Config, key string) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("config is nil")
	}
	parts := strings.Split(strings.TrimSpace(key), ".")
	if len(parts) == 0 || parts[0] == "" {
		return "", fmt.Errorf("empty key")
	}
	return getPath(reflect.ValueOf(cfg).Elem(), parts)
}

func setPath(v reflect.Value, parts []string, value string) error {
	for i, part := range parts {
		field, ok := findField(v, part)
		if !ok {
			return fmt.Errorf("unknown config key %q", strings.Join(parts, "."))
		}
		if i == len(parts)-1 {
			return setScalar(field, value)
		}
		v = derefOrAlloc(field)
		if v.Kind() != reflect.Struct {
			return fmt.Errorf("config key segment %q is not a struct", part)
		}
	}
	return nil
}

func getPath(v reflect.Value, parts []string) (string, error) {
	for i, part := range parts {
		field, ok := findField(v, part)
		if !ok {
			return "", fmt.Errorf("unknown config key %q", strings.Join(parts, "."))
		}
		if i == len(parts)-1 {
			return scalarString(field), nil
		}
		if field.Kind() == reflect.Pointer {
			if field.IsNil() {
				return "", nil
			}
			field = field.Elem()
		}
		if field.Kind() != reflect.Struct {
			return "", fmt.Errorf("config key segment %q is not a struct", part)
		}
		v = field
	}
	return "", fmt.Errorf("empty key")
}

// findField matches a struct field by its json tag (preferred) or Go field name,
// case-insensitively.
func findField(v reflect.Value, name string) (reflect.Value, bool) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := strings.Split(f.Tag.Get("json"), ",")[0]
		if tag == "-" {
			continue
		}
		if tag != "" && strings.EqualFold(tag, name) {
			return v.Field(i), true
		}
		if strings.EqualFold(f.Name, name) {
			return v.Field(i), true
		}
	}
	return reflect.Value{}, false
}

// derefOrAlloc dereferences a pointer field, allocating a zero value if nil.
// Non-pointers are returned unchanged.
func derefOrAlloc(field reflect.Value) reflect.Value {
	if field.Kind() == reflect.Pointer {
		if field.IsNil() {
			field.Set(reflect.New(field.Type().Elem()))
		}
		return field.Elem()
	}
	return field
}

func setScalar(field reflect.Value, value string) error {
	if !field.CanSet() {
		return fmt.Errorf("field is not settable")
	}
	switch field.Kind() {
	case reflect.String:
		field.SetString(value)
	case reflect.Bool:
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("expected bool for value %q", value)
		}
		field.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return fmt.Errorf("expected integer for value %q", value)
		}
		field.SetInt(n)
	case reflect.Slice:
		if field.Type().Elem().Kind() != reflect.String {
			return fmt.Errorf("unsupported slice element type")
		}
		field.Set(reflect.ValueOf(splitCSV(value)))
	default:
		return fmt.Errorf("unsupported field type %s", field.Kind())
	}
	return nil
}

func scalarString(field reflect.Value) string {
	if field.Kind() == reflect.Pointer {
		if field.IsNil() {
			return ""
		}
		field = field.Elem()
	}
	switch field.Kind() {
	case reflect.String:
		return field.String()
	case reflect.Bool:
		return strconv.FormatBool(field.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(field.Int(), 10)
	case reflect.Slice:
		n := field.Len()
		out := make([]string, n)
		for i := 0; i < n; i++ {
			out[i] = field.Index(i).String()
		}
		return strings.Join(out, ",")
	default:
		return fmt.Sprintf("%v", field.Interface())
	}
}

// splitCSV splits a comma-separated value, trimming whitespace and dropping
// empty entries.
func splitCSV(value string) []string {
	if value == "" {
		return []string{}
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
