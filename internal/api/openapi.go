package api

import (
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// This file holds the OpenAPI 3.1 description of the API, made from the route table when the
// handler is made, so it describes every route as it is registered.

const descriptionPath = "/api/v1/openapi.json"

func (api *handler) addDescriptionRoute() {
	api.add(route{
		method: http.MethodGet, path: descriptionPath, reach: reachAnyone,
		summary: "This description of the API, in OpenAPI 3.1.",
		status:  http.StatusOK, answer: map[string]any{}, serve: plain(api.showDescription),
	})
}

func (api *handler) showDescription(w http.ResponseWriter, _ *http.Request, _ caller) {
	answer(w, http.StatusOK, describe(api.table))
}

var pathNames = regexp.MustCompile(`\{([a-z_]+)\}`)

// describe returns the OpenAPI document of the routes.
func describe(table []route) map[string]any {
	collected := schemas{}
	errorSchema := collected.schemaOf(reflect.TypeFor[ErrorAnswer]())
	paths := map[string]map[string]any{}
	for _, entry := range table {
		operations := paths[entry.path]
		if operations == nil {
			operations = map[string]any{}
			paths[entry.path] = operations
		}
		operations[strings.ToLower(entry.method)] = operationOf(entry, collected, errorSchema)
	}
	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "Server panel API",
			"version": "1",
			"description": "Everything the panel does. Name the caller with Authorization: Bearer <secret>, an API token or a " +
				"session token from POST /api/v1/sessions. Errors are {\"error\": sentence, \"field\": name, \"code\": code}.",
		},
		"paths": paths,
		"components": map[string]any{
			"schemas":         collected,
			"securitySchemes": map[string]any{"bearer": map[string]any{"type": "http", "scheme": "bearer"}},
		},
		"security": []any{map[string]any{"bearer": []any{}}},
	}
}

// operationOf describes one route.
func operationOf(entry route, collected schemas, errorSchema map[string]any) map[string]any {
	operation := map[string]any{
		"operationId": operationID(entry),
		"summary":     entry.summary,
		"responses": map[string]any{
			strconv.Itoa(entry.status): answerOf(entry, collected),
			"default":                  map[string]any{"description": "An error.", "content": jsonContent(errorSchema)},
		},
	}
	if entry.reach == reachAnyone {
		operation["security"] = []any{}
	} else {
		operation["x-level"] = string(entry.level)
		operation["x-reach"] = reachText(entry)
	}
	var parameters []any
	for _, match := range pathNames.FindAllStringSubmatch(entry.path, -1) {
		parameters = append(parameters, map[string]any{"name": match[1], "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
	}
	if parameters != nil {
		operation["parameters"] = parameters
	}
	if entry.serve.request != nil {
		operation["requestBody"] = map[string]any{"required": true, "content": jsonContent(collected.schemaOf(entry.serve.request))}
	}
	return operation
}

// answerOf describes the answer of a route that went well.
func answerOf(entry route, collected schemas) map[string]any {
	described := map[string]any{"description": http.StatusText(entry.status)}
	if entry.answer != nil {
		described["content"] = jsonContent(collected.schemaOf(reflect.TypeOf(entry.answer)))
	}
	return described
}

func jsonContent(schema map[string]any) map[string]any {
	return map[string]any{"application/json": map[string]any{"schema": schema}}
}

// operationID names a route by its method and path: "get_api_v1_accounts_username".
func operationID(entry route) string {
	name := strings.ToLower(entry.method) + entry.path
	return strings.Map(func(character rune) rune {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') {
			return character
		}
		if character == '{' || character == '}' {
			return -1
		}
		return '_'
	}, name)
}

// reachText says in words which secrets reach a route.
func reachText(entry route) string {
	switch entry.reach {
	case reachOwnSession:
		return "a session of the account itself"
	case reachSessions:
		return "a session"
	case reachDeployers:
		if entry.isChanging() {
			return "a session, a token that does everything, or a token that deploys this domain"
		}
		return "a session, a token that reads or does everything, or a token that deploys this domain"
	}
	if entry.isChanging() {
		return "a session or a token that does everything"
	}
	return "a session or a token that reads or does everything"
}
