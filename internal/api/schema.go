package api

import (
	"reflect"
	"slices"
	"strings"
	"time"
)

// This file turns the Go types of the requests and answers into the JSON Schema of the OpenAPI
// description, so the description cannot say something the routes do not do.

// schemas collects the named types a description refers to, by their names.
type schemas map[string]any

var timeType = reflect.TypeFor[time.Time]()

// schemaOf returns the schema of a type. A named struct goes into the collection once and is
// referred to by its name.
func (collected schemas) schemaOf(of reflect.Type) map[string]any {
	switch {
	case of == timeType:
		return map[string]any{"type": "string", "format": "date-time"}
	case of.Kind() == reflect.Pointer:
		return nullable(collected.schemaOf(of.Elem()))
	case of.Kind() == reflect.Struct && of.Name() != "":
		name := schemaName(of)
		if _, isCollected := collected[name]; !isCollected {
			// The name goes in first, so a type that holds itself refers to itself and stops.
			collected[name] = nil
			collected[name] = collected.objectOf(of)
		}
		return map[string]any{"$ref": "#/components/schemas/" + name}
	case of.Kind() == reflect.Struct:
		return collected.objectOf(of)
	}
	return collected.valueOf(of)
}

// nullable returns the schema of a pointer: what it points to, or null.
func nullable(schema map[string]any) map[string]any {
	if kind, isOneType := schema["type"].(string); isOneType {
		schema["type"] = []string{kind, "null"}
		return schema
	}
	return map[string]any{"anyOf": []any{schema, map[string]any{"type": "null"}}}
}

// valueOf returns the schema of a type that is no struct.
func (collected schemas) valueOf(of reflect.Type) map[string]any {
	switch of.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": collected.schemaOf(of.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": collected.schemaOf(of.Elem())}
	case reflect.Interface:
		// Any value at all.
		return map[string]any{}
	}
	panic("the API has no schema for the type " + of.String())
}

// objectOf returns the schema of a struct: its fields by their JSON names. A field without
// omitempty is always in an answer, and so required.
func (collected schemas) objectOf(of reflect.Type) map[string]any {
	properties := map[string]any{}
	required := []string{}
	for name, field := range fieldsByJSONName(of) {
		properties[name] = collected.schemaOf(field.Type)
		_, options, _ := strings.Cut(field.Tag.Get("json"), ",")
		if !strings.Contains(options, "omitempty") && !strings.Contains(options, "omitzero") {
			required = append(required, name)
		}
	}
	slices.Sort(required)
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

// fieldsByJSONName returns the fields of a struct that JSON reads and writes, by their names.
func fieldsByJSONName(of reflect.Type) map[string]reflect.StructField {
	fields := map[string]reflect.StructField{}
	for field := range of.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if !field.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		fields[name] = field
	}
	return fields
}

// schemaName is the name a struct is known by in the description: its Go name.
func schemaName(of reflect.Type) string {
	return of.Name()
}
