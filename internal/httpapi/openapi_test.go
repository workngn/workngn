package httpapi

import (
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestOpenAPIResponses(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(t.Context()); err != nil {
		t.Error(err)
	}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if strings.Contains(path, "{workspaceId}") && (op.Responses.Status(401) == nil || op.Responses.Status(404) == nil) {
				t.Errorf("%s %s does not document the workspace access check", method, path)
			}
			for _, param := range op.Parameters {
				if (param.Value.Name == "before" || param.Value.Name == "after") && op.Responses.Status(400) == nil {
					t.Errorf("%s %s does not document invalid %s (400)", method, path, param.Value.Name)
				}
			}
			for code, response := range op.Responses.Map() {
				if d := response.Value.Description; d == nil || *d == "" {
					t.Errorf("%s %s has no description for %s", method, path, code)
				}
			}
			if op.RequestBody != nil && op.RequestBody.Value.Content["application/json"] != nil && op.Responses.Status(400) == nil {
				t.Errorf("%s %s does not document unreadable JSON (400)", method, path)
			}
		}
	}
}
