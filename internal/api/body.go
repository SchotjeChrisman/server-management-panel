package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"unicode"
)

// maxBodyBytes is the largest body a route reads, but for a route with a cap of its own.
const maxBodyBytes = 64 << 10

// The sentences of a body the API does not read.
const (
	messageUnreadable = "The body is not a JSON object with the fields of this route, each given once."
	messageTooLarge   = "The body is larger than this route reads."
	messageNotJSON    = "Send the body as Content-Type: application/json."
)

// readBody decodes the request's body into a value of T and says whether it could. It refuses,
// and answers the request itself, a body that is not one JSON object, that is larger than
// limit, that names a field T does not have letter for letter, gives a field twice, or has
// anything after the object.
func readBody[T any](w http.ResponseWriter, r *http.Request, limit int64) (T, bool) {
	var value T
	if !isJSON(r.Header.Get("Content-Type")) {
		answerError(w, http.StatusUnsupportedMediaType, messageNotJSON)
		return value, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		answerError(w, http.StatusRequestEntityTooLarge, messageTooLarge)
		return value, false
	}
	if err != nil || !isOneObjectWithoutRepeats(body) || !hasExactNames(body, reflect.TypeFor[T]()) {
		answerError(w, http.StatusBadRequest, messageUnreadable)
		return value, false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		answerError(w, http.StatusBadRequest, messageUnreadable)
		return value, false
	}
	return value, true
}

// isJSON says whether a Content-Type header names JSON, with or without its parameters.
func isJSON(contentType string) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	return strings.EqualFold(strings.TrimSpace(mediaType), "application/json")
}

// isOneObjectWithoutRepeats says whether body is exactly one JSON object, with nothing after it,
// in which no object gives a name twice. encoding/json keeps the last of two values under one
// name, and takes "Username" for "username", so a second "username" in any spelling would go by
// unchecked; such a body is refused as a whole instead.
func isOneObjectWithoutRepeats(body []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(body))
	first, err := decoder.Token()
	if err != nil || first != json.Delim('{') {
		return false
	}
	if !hasNoRepeatsInObject(decoder) {
		return false
	}
	_, err = decoder.Token()
	return errors.Is(err, io.EOF)
}

// hasNoRepeatsInObject reads the rest of an object whose "{" was read, and of every object and
// array inside it, and says whether it was valid JSON that gives no name twice in one object.
func hasNoRepeatsInObject(decoder *json.Decoder) bool {
	names := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		name, isName := token.(string)
		if err != nil || !isName || names[foldedName(name)] {
			return false
		}
		names[foldedName(name)] = true
		if !hasNoRepeatsInValue(decoder) {
			return false
		}
	}
	closing, err := decoder.Token()
	return err == nil && closing == json.Delim('}')
}

// foldedName is a name as encoding/json matches it to a field: every letter is the same as any
// letter it folds to under Unicode, the Kelvin sign as k and the long s as s among them.
func foldedName(name string) string {
	return strings.Map(func(letter rune) rune {
		smallest := letter
		for other := unicode.SimpleFold(letter); other != letter; other = unicode.SimpleFold(other) {
			smallest = min(smallest, other)
		}
		return smallest
	}, name)
}

// hasExactNames says whether every name in body is the JSON name of a field of the type it is
// decoded into, letter for letter. encoding/json takes "Suspended" for "suspended"; the API takes
// only the name its description gives.
func hasExactNames(body []byte, of reflect.Type) bool {
	var parsed any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return false
	}
	return areNamesExact(parsed, of)
}

// areNamesExact says whether the names of a parsed value are those of the type it is decoded
// into. A value of another shape is left to the decoder, which refuses it.
func areNamesExact(value any, of reflect.Type) bool {
	for of.Kind() == reflect.Pointer {
		of = of.Elem()
	}
	switch parsed := value.(type) {
	case map[string]any:
		if of.Kind() == reflect.Map {
			for _, inner := range parsed {
				if !areNamesExact(inner, of.Elem()) {
					return false
				}
			}
			return true
		}
		if of.Kind() != reflect.Struct || of == timeType {
			return true
		}
		fields := fieldsByJSONName(of)
		for name, inner := range parsed {
			field, isField := fields[name]
			if !isField || !areNamesExact(inner, field.Type) {
				return false
			}
		}
	case []any:
		if of.Kind() != reflect.Slice && of.Kind() != reflect.Array {
			return true
		}
		for _, inner := range parsed {
			if !areNamesExact(inner, of.Elem()) {
				return false
			}
		}
	}
	return true
}

// hasNoRepeatsInValue reads one value and says whether it was valid JSON without a repeated name.
func hasNoRepeatsInValue(decoder *json.Decoder) bool {
	token, err := decoder.Token()
	if err != nil {
		return false
	}
	switch token {
	case json.Delim('{'):
		return hasNoRepeatsInObject(decoder)
	case json.Delim('['):
		for decoder.More() {
			if !hasNoRepeatsInValue(decoder) {
				return false
			}
		}
		closing, err := decoder.Token()
		return err == nil && closing == json.Delim(']')
	}
	return true
}
