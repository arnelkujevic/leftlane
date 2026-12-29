package policy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// OpenCode evaluates rules in order. Never sort existing permissions.
type object struct {
	keys   []string
	fields map[string]any
}

func (o *object) set(key string, v any) {
	if _, ok := o.fields[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.fields[key] = v
}

func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}

func (o *object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := encode(k)
		b.Write(key)
		b.WriteByte(':')
		v, err := encode(o.fields[k])
		if err != nil {
			return nil, err
		}
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func decode(d *json.Decoder) (any, error) {
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		o := &object{fields: make(map[string]any)}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return nil, err
			}
			k := key.(string)
			if _, ok := o.fields[k]; ok {
				return nil, fmt.Errorf("duplicate field %q", k)
			}
			v, err := decode(d)
			if err != nil {
				return nil, err
			}
			o.set(k, v)
		}
		_, err = d.Token()
		return o, err
	case json.Delim('['):
		a := []any{}
		for d.More() {
			v, err := decode(d)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		}
		_, err = d.Token()
		return a, err
	default:
		return token, nil
	}
}

func field(v any, key string) any {
	if o, ok := v.(*object); ok {
		return o.fields[key]
	}
	return nil
}

func (p *policy) settings(name string, data []byte) ([]byte, error) {
	if !json.Valid(data) {
		return nil, fmt.Errorf("invalid JSON")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	root, err := decode(d)
	if err != nil {
		return nil, err
	}
	switch name {
	case "opencode.json":
		bash, ok := field(field(root, "permission"), "bash").(*object)
		if !ok {
			return nil, fmt.Errorf("expected permission.bash object")
		}
		for _, rule := range p.rules {
			bash.set(rule, "deny")
		}
	case ".claude/settings.json":
		permissions, _ := field(root, "permissions").(*object)
		deny, ok := field(permissions, "deny").([]any)
		if !ok {
			return nil, fmt.Errorf("expected permissions.deny list")
		}
		for _, rule := range p.rules {
			item := "Bash(" + rule + ")"
			if !slices.Contains(deny, any(item)) {
				deny = append(deny, item)
			}
		}
		permissions.set("deny", deny)
	}
	if name != "opencode.json" {
		event, timeout := "Stop", p.Seconds.Hook
		if name == ".gemini/settings.json" {
			event, timeout = "AfterAgent", timeout*1000
		}
		groups, _ := field(field(root, "hooks"), event).([]any)
		count := 0
		for _, group := range groups {
			hooks, ok := field(group, "hooks").([]any)
			if !ok {
				return nil, fmt.Errorf("expected hooks list")
			}
			for _, hook := range hooks {
				command, ok := field(hook, "command").(string)
				if !ok {
					return nil, fmt.Errorf("expected hook command")
				}
				if strings.Contains(command, "scripts/stop.sh") {
					hook.(*object).set("timeout", timeout)
					count++
				}
			}
		}
		if count != 1 {
			return nil, fmt.Errorf("expected one stop command")
		}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err = enc.Encode(root)
	return b.Bytes(), err
}
