package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type sampleBody struct {
	Name  string   `json:"name"`
	Tags  []string `json:"tags"`
	Inner struct {
		Port int `json:"port"`
	} `json:"inner"`
}

func TestReadBodyTakesOneObjectOfKnownFields(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := jsonRequest(`{"name": "alice", "tags": ["a", "b"], "inner": {"port": 22}}`)
	body, isRead := readBody[sampleBody](recorder, request, maxBodyBytes)
	if !isRead || body.Name != "alice" || len(body.Tags) != 2 || body.Inner.Port != 22 {
		t.Fatalf("read %v %+v, answered %d %s", isRead, body, recorder.Code, recorder.Body)
	}
}

func TestReadBodyRefusesWhatItCannotTrust(t *testing.T) {
	for _, test := range []struct {
		name, body, contentType string
		limit                   int64
		status                  int
	}{
		{"unknown field", `{"name": "a", "role": "admin"}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"field twice", `{"name": "a", "name": "b"}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"a field in another spelling", `{"Name": "a"}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"a field inside in another spelling", `{"inner": {"Port": 1}}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"field twice in two spellings", `{"name": "a", "Name": "b"}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"field twice with the Kelvin sign", "{\"kind\": \"a\", \"\u212aind\": \"b\"}", "application/json", maxBodyBytes, http.StatusBadRequest},
		{"field twice inside", `{"inner": {"port": 1, "port": 2}}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"field twice in an array's object", `{"tags": [], "inner": {"port": 1}, "x": [{"a": 1, "a": 2}]}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"trailing data", `{"name": "a"} {}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"array", `["a"]`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"empty", ``, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"broken", `{"name": `, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"wrong type", `{"name": 7}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"null for a text", `{"name": null}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"null for a number inside", `{"inner": {"port": null}}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"null for an object", `{"inner": null}`, "application/json", maxBodyBytes, http.StatusBadRequest},
		{"form", `name=a`, "application/x-www-form-urlencoded", maxBodyBytes, http.StatusUnsupportedMediaType},
		{"too large", `{"name": "` + strings.Repeat("a", 100) + `"}`, "application/json", 50, http.StatusRequestEntityTooLarge},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := jsonRequest(test.body)
			request.Header.Set("Content-Type", test.contentType)
			if _, isRead := readBody[sampleBody](recorder, request, test.limit); isRead || recorder.Code != test.status {
				t.Fatalf("read %v, answered %d %s, want %d", isRead, recorder.Code, recorder.Body, test.status)
			}
		})
	}
}

func TestReadBodyTakesJSONWithACharset(t *testing.T) {
	request := jsonRequest(`{"name": "a"}`)
	request.Header.Set("Content-Type", "Application/JSON; charset=utf-8")
	if _, isRead := readBody[sampleBody](httptest.NewRecorder(), request, maxBodyBytes); !isRead {
		t.Fatal("a JSON body with a charset was refused")
	}
}

func jsonRequest(body string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/api/v1/sample", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	return request
}
