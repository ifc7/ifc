package compare_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/ifc7/ifc/pkg/plugins/contract"
	"github.com/ifc7/ifc/pkg/plugins/openapi/compare"
)

const before = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /pets:
    get:
      parameters:
        - {name: limit, in: query, schema: {type: integer}}
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: {type: object, properties: {id: {type: string}, name: {type: string}}, required: [id]}
  /old:
    get: {responses: {"200": {description: ok}}}
  /beta:
    get:
      x-stability-level: alpha
      parameters:
        - {name: q, in: query, schema: {type: integer}}
      responses: {"200": {description: ok}}
  /draft:
    get: {x-stability-level: draft, responses: {"200": {description: ok}}}
`

const after = `openapi: 3.0.3
info: {title: t, version: "2"}
paths:
  /pets:
    get:
      parameters:
        - {name: limit, in: query, schema: {type: string}}
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: {type: object, properties: {id: {type: string}}, required: [id]}
    post: {responses: {"201": {description: ok}}}
  /beta:
    get:
      x-stability-level: alpha
      parameters:
        - {name: q, in: query, schema: {type: string}}
      responses: {"200": {description: ok}}
`

func doc(s string) contract.SpecificationDocument {
	return contract.NewSpecificationDocument([]byte(s), contract.FileFormatYAML)
}

func TestPlugin_Compare(t *testing.T) {
	t.Parallel()
	out, err := compare.Plugin{}.Compare(contract.CompareInput{
		InterfaceType: contract.InterfaceTypeOpenAPI,
		Before:        doc(before),
		After:         doc(after),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Breaking {
		t.Fatal("expected a breaking change")
	}
	byPointer := map[string]contract.Change{}
	for _, c := range out.Changes {
		byPointer[c.Pointer] = c
		if len(c.Fingerprint) != 64 {
			t.Errorf("%s: fingerprint %q", c.Pointer, c.Fingerprint)
		}
	}
	for _, want := range []struct {
		pointer, kind string
		breaking      bool
		level         contract.ChangeLevel
		stability     string
	}{
		{"/paths/~1old", "paths.path.removed", true, contract.ChangeLevelError, ""},
		{"/paths/~1draft", "paths.path.removed", false, contract.ChangeLevelWarn, "x-stability-level: draft"},
		{"/paths/~1pets/post", "pathItem.operation.added", false, contract.ChangeLevelWarn, ""},
		{"/paths/~1pets/get/parameters/limit/schema/type", "schema.type.modified", true, contract.ChangeLevelError, ""},
		{"/paths/~1beta/get/parameters/q/schema/type", "schema.type.modified", false, contract.ChangeLevelWarn, "x-stability-level: alpha"},
		{"/paths/~1pets/get/responses/200/content/application~1json/schema/properties/name", "schema.properties.removed", true, contract.ChangeLevelError, ""},
		{"/info/version", "info.version.modified", false, contract.ChangeLevelWarn, ""},
	} {
		got, ok := byPointer[want.pointer]
		if !ok {
			t.Errorf("no change at %s; got %v", want.pointer, out.Changes)
			continue
		}
		if got.Kind != want.kind || got.Breaking != want.breaking || got.Level != want.level || got.Stability != want.stability {
			t.Errorf("%s = %+v", want.pointer, got)
		}
	}
	counts := out.Extra["changeCounts"].(map[string]int)
	if counts["breaking"]+counts["nonBreaking"] != len(out.Changes) || counts["breaking"] != 3 {
		t.Errorf("changeCounts = %v for %d changes", counts, len(out.Changes))
	}
	if out.Changes[0].Breaking != true {
		t.Error("breaking changes sort first")
	}

	t.Run("deterministic", func(t *testing.T) {
		t.Parallel()
		again, _ := compare.Plugin{}.Compare(contract.CompareInput{InterfaceType: contract.InterfaceTypeOpenAPI, Before: doc(before), After: doc(after)})
		if again.Raw != out.Raw {
			t.Fatalf("raw differs between runs:\n%s\n---\n%s", out.Raw, again.Raw)
		}
	})
	t.Run("no changes", func(t *testing.T) {
		t.Parallel()
		same, err := compare.Plugin{}.Compare(contract.CompareInput{InterfaceType: contract.InterfaceTypeOpenAPI, Before: doc(before), After: doc(before)})
		if err != nil || same.Breaking || len(same.Changes) != 0 || same.Changes == nil {
			t.Fatalf("same = %+v, %v", same, err)
		}
	})
	t.Run("wrong type", func(t *testing.T) {
		t.Parallel()
		if _, err := (compare.Plugin{}).Compare(contract.CompareInput{InterfaceType: contract.InterfaceTypeJSONSchema}); err == nil {
			t.Fatal("expected error")
		}
	})
}

func compareYAML(t *testing.T, before, after string) map[string][]contract.Change {
	t.Helper()
	out, err := compare.Plugin{}.Compare(contract.CompareInput{
		InterfaceType: contract.InterfaceTypeOpenAPI,
		Before:        doc(before),
		After:         doc(after),
	})
	if err != nil {
		t.Fatal(err)
	}
	byPointer := map[string][]contract.Change{}
	for _, c := range out.Changes {
		byPointer[c.Pointer] = append(byPointer[c.Pointer], c)
	}
	return byPointer
}

const dirBefore = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /pets:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                required: [id]
                properties: {id: {type: string}, pet: {$ref: '#/components/schemas/Pet'}}
    post:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/NewPet'}
      responses:
        "201": {description: ok}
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
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Shared'}
components:
  schemas:
    Pet: {type: object, required: [id, name], properties: {owner: {$ref: '#/components/schemas/Owner'}}}
    Owner: {type: object, required: [id]}
    NewPet: {type: object, required: [name, nick]}
    Shared: {type: object, required: [a]}
    Event: {type: object, required: [id]}
    Unused: {type: object, required: [id]}
`

func TestPlugin_CompareRequiredByDirection(t *testing.T) {
	t.Parallel()
	after := strings.NewReplacer(
		"required: [id]\n                properties", "required: [id, when]\n                properties", // inline response: added
		"Pet: {type: object, required: [id, name]", "Pet: {type: object, required: [id]", // response: removed
		"Owner: {type: object, required: [id]}", "Owner: {type: object, required: [id, email]}", // response via Pet: added
		"NewPet: {type: object, required: [name, nick]}", "NewPet: {type: object, required: [name, kind]}", // request: removed nick, added kind
		"Shared: {type: object, required: [a]}", "Shared: {type: object, required: []}", // both: removed
		"Event: {type: object, required: [id]}", "Event: {type: object, required: [id, at]}", // callback: added, sent by the server
		"Unused: {type: object, required: [id]}", "Unused: {type: object, required: [id, x]}", // no operation: added
	).Replace(dirBefore)
	got := compareYAML(t, dirBefore, after)
	for _, want := range []struct {
		pointer  string
		breaking bool
	}{
		{"/paths/~1pets/get/responses/200/content/application~1json/schema/required/when", false},
		{"/components/schemas/Pet/required/name", true},
		{"/components/schemas/Owner/required/email", false},
		{"/components/schemas/NewPet/required/nick", false},
		{"/components/schemas/NewPet/required/kind", true},
		{"/components/schemas/Shared/required/a", true},
		{"/components/schemas/Event/required/at", false},
		{"/components/schemas/Unused/required/x", true},
	} {
		cs := got[want.pointer]
		if len(cs) != 1 {
			t.Errorf("%s: %d changes, want 1; all: %v", want.pointer, len(cs), got)
			continue
		}
		c := cs[0]
		wantLevel := contract.ChangeLevelWarn
		if want.breaking {
			wantLevel = contract.ChangeLevelError
		}
		if c.Breaking != want.breaking || c.Level != wantLevel {
			t.Errorf("%s: breaking=%v level=%s, want %v %s", want.pointer, c.Breaking, c.Level, want.breaking, wantLevel)
		}
	}
}

// Enum values also depend on direction: a client may not know a value that is
// new in a response, and a server may refuse a value removed from a request.
func TestPlugin_CompareEnumByDirection(t *testing.T) {
	t.Parallel()
	const before = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /pets:
    post:
      requestBody:
        content:
          application/json:
            schema: {$ref: '#/components/schemas/In'}
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Out'}
components:
  schemas:
    In: {type: string, enum: [a, b]}
    Out: {type: string, enum: [a, b]}
`
	got := compareYAML(t, before, strings.ReplaceAll(before, "enum: [a, b]", "enum: [a, c]"))
	for pointer, want := range map[string]map[string]bool{
		"/components/schemas/In/enum":  {"schema.enum.added": false, "schema.enum.removed": true},
		"/components/schemas/Out/enum": {"schema.enum.added": true, "schema.enum.removed": false},
	} {
		kinds := map[string]bool{}
		for _, c := range got[pointer] {
			kinds[c.Kind] = c.Breaking
		}
		if !reflect.DeepEqual(kinds, want) {
			t.Errorf("%s: breaking by kind = %v, want %v", pointer, kinds, want)
		}
	}
}

func TestPlugin_CompareParameterListNamesEach(t *testing.T) {
	t.Parallel()
	const withParams = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /pets:
    parameters:
      - {name: trace, in: header, schema: {type: string}}
    get:
      parameters:
        - {name: limit, in: query, schema: {type: integer}}
        - {name: id, in: query, required: true, schema: {type: integer}}
        - $ref: '#/components/parameters/Page'
      responses: {"200": {description: ok}}
components:
  parameters:
    Page: {name: page, in: query, schema: {type: integer}}
`
	const without = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /pets:
    get:
      responses: {"200": {description: ok}}
components:
  parameters:
    Page: {name: page, in: query, schema: {type: integer}}
`
	msgs := func(cs []contract.Change) map[string]bool {
		m := map[string]bool{}
		for _, c := range cs {
			m[c.Message] = c.Breaking
		}
		return m
	}
	t.Run("removed", func(t *testing.T) {
		t.Parallel()
		got := compareYAML(t, withParams, without)
		want := map[string]bool{
			`removed parameters "limit"`: true, `removed parameters "id"`: true,
			`removed parameters "page"`: true,
		}
		if m := msgs(got["/paths/~1pets/get/parameters"]); !reflect.DeepEqual(m, want) {
			t.Errorf("operation: got %v, want %v", m, want)
		}
		if m := msgs(got["/paths/~1pets/parameters"]); !reflect.DeepEqual(m, map[string]bool{`removed parameters "trace"`: true}) {
			t.Errorf("path item: got %v", m)
		}
	})
	t.Run("added", func(t *testing.T) {
		t.Parallel()
		got := compareYAML(t, without, withParams)
		want := map[string]bool{
			`added parameters "limit"`: false, `added parameters "id"`: true,
			`added parameters "page"`: false,
		}
		if m := msgs(got["/paths/~1pets/get/parameters"]); !reflect.DeepEqual(m, want) {
			t.Errorf("operation: got %v, want %v", m, want)
		}
	})
}

func TestPlugin_CompareParameterListRefs(t *testing.T) {
	t.Parallel()
	const head = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /owners:
    get:
      parameters:
        - {name: id, in: query, required: true, schema: {type: integer}}
      responses: {"200": {description: ok}}
  /pets:
    get:
`
	const tail = `      responses: {"200": {description: ok}}
`
	const params = `      parameters:
        - $ref: '#/paths/~1owners/get/parameters/0'
`
	got := compareYAML(t, head+tail, head+params+tail)["/paths/~1pets/get/parameters"]
	if len(got) != 1 || got[0].Message != `added parameters "id"` || !got[0].Breaking {
		t.Errorf("got %+v, want one breaking change that names id", got)
	}
}
