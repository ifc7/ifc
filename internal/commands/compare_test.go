package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// compareSpecs writes before and after into a fresh directory, runs
// `ifc compare -v` on them there and returns stdout.
func compareSpecs(t *testing.T, before, after string) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("NO_COLOR", "1")
	for name, body := range map[string]string{"v1.yaml": before, "v2.yaml": after} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stdout, stderr, err := runIfc(t, "compare", "-v", "v1.yaml", "v2.yaml")
	if err != nil {
		t.Fatalf("compare failed: %v\nstderr: %s", err, stderr)
	}
	return stdout
}

func wantLines(t *testing.T, stdout string, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if !strings.Contains(stdout, l+"\n") {
			t.Errorf("missing line %q in output:\n%s", l, stdout)
		}
	}
}

const petsV1 = `openapi: 3.0.3
info: {title: pets, version: "1"}
paths:
  /pets:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Pet'}
    post:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/NewPet'}
      responses: {"201": {description: created}}
  /shared:
    put:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Shared'}
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Shared'}
components:
  schemas:
    Pet:
      type: object
      required: [id, name]
      properties:
        id: {type: integer}
        name: {type: string}
    NewPet:
      type: object
      required: [name, nick]
      properties:
        name: {type: string}
        nick: {type: string}
    Shared:
      type: object
      required: [a]
      properties:
        a: {type: string}
        b: {type: string}
`

// R1: a new required property in a schema used only in responses does not
// break clients.
func TestCompare_ResponseOnlyRequiredAddedIsNotBreaking(t *testing.T) {
	after := strings.NewReplacer(
		"required: [id, name]", "required: [id, name, tag]",
		"name: {type: string}\n    NewPet", "name: {type: string}\n        tag: {type: string}\n    NewPet",
	).Replace(petsV1)
	out := compareSpecs(t, petsV1, after)
	wantLines(t, out,
		"breaking: false",
		`NON-BREAKING schema.required.added /components/schemas/Pet/required/tag: added required "tag"`,
	)
}

// R2: dropping a required property from a schema used only in requests
// does not break clients.
func TestCompare_RequestOnlyRequiredRemovedIsNotBreaking(t *testing.T) {
	after := strings.Replace(petsV1, "required: [name, nick]", "required: [name]", 1)
	out := compareSpecs(t, petsV1, after)
	wantLines(t, out,
		"breaking: false",
		`NON-BREAKING schema.required.removed /components/schemas/NewPet/required/nick: removed required "nick"`,
	)
}

// R3: a schema used in both directions, and a request-only added required,
// stay breaking.
func TestCompare_SharedSchemaStaysBreaking(t *testing.T) {
	after := strings.NewReplacer(
		"required: [a]", "required: [a, b]",
		"required: [name, nick]", "required: [name, nick, id]",
	).Replace(petsV1)
	out := compareSpecs(t, petsV1, after)
	wantLines(t, out,
		"breaking: true",
		`BREAKING schema.required.added /components/schemas/Shared/required/b: added required "b"`,
		`BREAKING schema.required.added /components/schemas/NewPet/required/id: added required "id"`,
	)
}

// R4: removing a whole parameter list names each parameter.
func TestCompare_RemovedParameterListNamesEach(t *testing.T) {
	const before = `openapi: 3.0.3
info: {title: pets, version: "1"}
paths:
  /pets:
    get:
      parameters:
        - {name: limit, in: query, schema: {type: integer}}
        - {name: page, in: query, schema: {type: integer}}
      responses: {"200": {description: ok}}
`
	const after = `openapi: 3.0.3
info: {title: pets, version: "1"}
paths:
  /pets:
    get:
      responses: {"200": {description: ok}}
`
	out := compareSpecs(t, before, after)
	wantLines(t, out,
		`BREAKING operation.parameters.removed /paths/~1pets/get/parameters: removed parameters "limit"`,
		`BREAKING operation.parameters.removed /paths/~1pets/get/parameters: removed parameters "page"`,
	)
}
