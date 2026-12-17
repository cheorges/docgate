package server_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cheorges/docgate/internal/server"
)

// openAPIOperation is the part of an operation in openapi.json the checks read.
type openAPIOperation struct {
	Responses map[string]any   `json:"responses"`
	Security  []map[string]any `json:"security"`
	Tags      []string         `json:"tags"`
}

// openAPISpec maps each path of openapi.json to its operations by lower-case method. Other
// keys of a path item, such as shared parameters, are left out. Tags holds the names of the
// top-level tags, which group the operations in the API reference.
type openAPISpec struct {
	Paths map[string]map[string]openAPIOperation
	Tags  []string
}

var httpMethods = []string{"get", "put", "post", "delete", "patch", "head", "options", "trace"}

// renderedMethods are the methods site/.vitepress/theme/ApiReference.vue lists; an operation
// with another method would be missing from the API reference.
var renderedMethods = []string{"get", "put", "post", "delete", "patch"}

func readOpenAPI(t *testing.T) openAPISpec {
	t.Helper()
	data, err := os.ReadFile("../../site/public/openapi.json")
	if err != nil {
		t.Fatalf("read openapi.json: %v", err)
	}
	var raw struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
		Tags  []struct {
			Name string `json:"name"`
		} `json:"tags"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("parse openapi.json: %v", err)
	}
	spec := openAPISpec{Paths: map[string]map[string]openAPIOperation{}}
	for _, tag := range raw.Tags {
		spec.Tags = append(spec.Tags, tag.Name)
	}
	for path, item := range raw.Paths {
		spec.Paths[path] = map[string]openAPIOperation{}
		for key, value := range item {
			if !slices.Contains(httpMethods, key) {
				continue
			}
			var op openAPIOperation
			if err := json.Unmarshal(value, &op); err != nil {
				t.Fatalf("parse %s %s: %v", key, path, err)
			}
			spec.Paths[path][key] = op
		}
	}
	return spec
}

// operation turns a ServeMux pattern into "METHOD /path" in OpenAPI form. The catch-all
// "GET /" is docgate's 404 and has no operation; it returns "".
func operation(pattern string) string {
	method, path, _ := strings.Cut(pattern, " ")
	switch path {
	case "/":
		return ""
	case "/{$}":
		path = "/"
	}
	path = strings.ReplaceAll(path, "...}", "}")
	return method + " " + path
}

func TestOpenAPIMatchesRoutes(t *testing.T) {
	_, patterns, err := server.NewHandler(testConfig(t), server.Deps{
		Now:    time.Now,
		GitHub: server.GitHubEndpoints{WebURL: "http://github.invalid", APIURL: "http://api.github.invalid"},
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	var routes []string
	for _, p := range patterns {
		if op := operation(p); op != "" {
			routes = append(routes, op)
		}
	}

	spec := readOpenAPI(t)
	var documented []string
	for path, ops := range spec.Paths {
		for method := range ops {
			documented = append(documented, strings.ToUpper(method)+" "+path)
		}
	}

	for _, r := range routes {
		if !slices.Contains(documented, r) {
			t.Errorf("route %q is missing from openapi.json", r)
		}
	}
	for _, d := range documented {
		if !slices.Contains(routes, d) {
			t.Errorf("openapi.json documents %q, which docgate does not serve", d)
		}
	}
}

func TestOpenAPIOperationsAreComplete(t *testing.T) {
	spec := readOpenAPI(t)
	for path, ops := range spec.Paths {
		for method, op := range ops {
			if len(op.Responses) == 0 {
				t.Errorf("%s %s has no responses", method, path)
			}
			if !slices.Contains(renderedMethods, method) {
				t.Errorf("%s %s uses a method the API reference does not list", method, path)
			}
			if !slices.ContainsFunc(op.Tags, func(tag string) bool { return slices.Contains(spec.Tags, tag) }) {
				t.Errorf("%s %s has no tag from the top-level tags, so the API reference leaves it out", method, path)
			}
			if strings.HasPrefix(path, "/_api/") && !declares(op, "deployToken") {
				t.Errorf("%s %s does not declare the deploy token", method, path)
			}
			if strings.Contains(path, "/private") && !declares(op, "session") {
				t.Errorf("%s %s does not declare the login session", method, path)
			}
		}
	}
}

// declares reports whether op names the security scheme.
func declares(op openAPIOperation, scheme string) bool {
	for _, s := range op.Security {
		if _, ok := s[scheme]; ok {
			return true
		}
	}
	return false
}
