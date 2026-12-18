package compare

import "testing"

const dirSpec = `openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /pets:
    parameters:
      - {name: trace, in: header, schema: {$ref: '#/components/schemas/Trace'}}
    get:
      parameters:
        - $ref: '#/components/parameters/Limit'
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: {type: array, items: {$ref: '#/components/schemas/Pet'}}
        "404": {$ref: '#/components/responses/NotFound'}
    post:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/NewPet'}
      responses:
        "201":
          description: ok
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Shared'}
      callbacks:
        done:
          '{$request.body#/url}':
            post:
              requestBody:
                content:
                  application/json:
                    schema: {$ref: '#/components/schemas/Event'}
              responses: {"200": {description: ok}}
  /shared:
    put:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Shared'}
      responses: {"204": {description: ok}}
webhooks:
  created:
    post:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Hook'}
      responses: {"200": {description: ok}}
components:
  parameters:
    Limit: {name: limit, in: query, schema: {$ref: '#/components/schemas/Count'}}
  responses:
    NotFound:
      description: missing
      content:
        application/json:
          schema: {$ref: '#/components/schemas/Problem'}
  schemas:
    Pet:
      type: object
      properties:
        owner: {$ref: '#/components/schemas/Owner'}
        self: {$ref: '#/components/schemas/Pet'}
    Owner: {type: object}
    NewPet: {type: object, allOf: [{$ref: '#/components/schemas/Base'}]}
    Base: {type: object}
    Shared: {type: object}
    Event: {type: object}
    Hook: {type: object}
    Count: {type: integer}
    Trace: {type: string}
    Problem: {type: object}
    Unused: {type: object}
`

func TestPointerDirection(t *testing.T) {
	t.Parallel()
	doc := parseTree([]byte(dirSpec))
	if doc == nil {
		t.Fatal("spec did not parse")
	}
	dirs := directions(doc)
	for _, tc := range []struct {
		pointer string
		want    direction
	}{
		{"/components/schemas/Pet/required/tag", dirResponse},
		{"/components/schemas/Owner/required/x", dirResponse},                // via Pet
		{"/components/schemas/Pet/properties/owner/required/x", dirResponse}, // nested inline
		{"/components/schemas/Problem/required/x", dirResponse},              // via components/responses
		{"/components/schemas/NewPet/required/x", dirRequest},
		{"/components/schemas/Base/required/x", dirRequest}, // via allOf
		{"/components/schemas/Count", dirRequest},           // via components/parameters
		{"/components/schemas/Trace", dirRequest},           // path-level parameter
		{"/components/schemas/Shared/required/x", dirBoth},
		{"/components/schemas/Event/required/x", dirBoth}, // callback
		{"/components/schemas/Hook/required/x", dirBoth},  // webhook
		{"/components/schemas/Unused/required/x", 0},
		{"/paths/~1pets/get/responses/200/content/application~1json/schema/required/x", dirResponse},
		{"/paths/~1pets/post/requestBody/content/application~1json/schema/required/x", dirRequest},
		{"/paths/~1pets/get/parameters/limit/schema/required/x", dirRequest},
		{"/paths/~1pets/parameters/trace/schema", dirRequest},
		{"/paths/~1pets/post/callbacks/done", dirBoth},
		{"/webhooks/created/post/responses/200", dirBoth},
		{"/info/title", 0},
	} {
		if got := pointerDirection(doc, dirs, tc.pointer); got != tc.want {
			t.Errorf("%s: direction %d, want %d", tc.pointer, got, tc.want)
		}
	}
}

func TestLookup(t *testing.T) {
	t.Parallel()
	doc := parseTree([]byte(dirSpec))
	if got, _ := lookup(doc, "/paths/~1pets/get/parameters/0/$ref").(string); got != "#/components/parameters/Limit" {
		t.Errorf("array index: got %q", got)
	}
	for _, p := range []string{"/nope", "/paths/~1pets/get/parameters/9", "/paths/~1pets/get/parameters/x", "/info/title/deeper"} {
		if got := lookup(doc, p); got != nil {
			t.Errorf("%s: got %v, want nil", p, got)
		}
	}
}
