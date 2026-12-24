package compare

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"unicode"

	wcmodel "github.com/pb33f/libopenapi/what-changed/model"

	"github.com/ifc7/ifc/pkg/governance/changes"
	"github.com/ifc7/ifc/pkg/governance/findings"
	"github.com/ifc7/ifc/pkg/plugins/contract"
	"github.com/ifc7/ifc/pkg/spec"
)

// StabilityExtension marks an operation's stability. Changes to an
// operation at an unstable level are never breaking.
const StabilityExtension = "x-stability-level"

// UnstableLevels are the x-stability-level values whose operations may
// change without a breaking change.
var UnstableLevels = []string{"draft", "alpha"}

var httpMethods = map[string]bool{
	"get": true, "put": true, "post": true, "delete": true, "options": true,
	"head": true, "patch": true, "trace": true, "query": true,
}

var statusCode = regexp.MustCompile(`^([1-5][0-9X]{2}|default)$`)

// fieldSegments maps a what-changed field's json tag to the OpenAPI key it
// stands for. An empty segment means the field holds a map whose keys are
// the OpenAPI keys (paths, response codes).
var fieldSegments = map[string]string{
	"pathItems":            "",
	"response":             "",
	"requestBodies":        "requestBody",
	"externalDoc":          "externalDocs",
	"securityRequirements": "security",
	"extensions":           "",
	"itemSchemas":          "itemSchema",
}

// collectChanges walks libopenapi's change tree and flattens it into
// structured change records with JSON Pointers into the documents.
func collectChanges(root *wcmodel.DocumentChanges, before, after map[string]any) []contract.Change {
	w := &walker{before: before, after: after}
	w.walk(reflect.ValueOf(root), "", "document")
	changes.Sort(w.out)
	return w.out
}

type walker struct {
	before, after map[string]any
	out           []contract.Change
	// beforeDirs and afterDirs cache directions() of each document.
	beforeDirs, afterDirs map[string]direction
}

// walk visits v, a what-changed node at pointer ptr. object names the
// nearest enclosing *Changes struct, which owns any leaf Change found.
func (w *walker) walk(v reflect.Value, ptr, object string) {
	if !v.IsValid() {
		return
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return
		}
		if c, ok := v.Interface().(*wcmodel.Change); ok {
			w.add(c, ptr, object)
			return
		}
		w.walk(v.Elem(), ptr, object)
	case reflect.Struct:
		t := v.Type()
		if name := t.Name(); strings.HasSuffix(name, "Changes") && name != "PropertyChanges" {
			object = lowerFirst(strings.TrimSuffix(name, "Changes"))
		}
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			if f.Anonymous {
				w.walk(v.Field(i), ptr, object)
				continue
			}
			tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if tag == "" || tag == "-" {
				continue
			}
			if tag == "changes" {
				// PropertyChanges.Changes: the leaf changes of this object.
				w.walk(v.Field(i), ptr, object)
				continue
			}
			seg, mapped := fieldSegments[tag]
			if !mapped {
				seg = tag
			}
			if tag == "schemas" && object != "components" {
				seg = "schema"
			}
			child := ptr
			if seg != "" {
				child += "/" + findings.EscapePointerToken(seg)
			}
			w.walk(v.Field(i), child, object)
		}
	case reflect.Slice:
		for i := range v.Len() {
			el := v.Index(i)
			seg := fmt.Sprint(i)
			if p, ok := el.Interface().(*wcmodel.ParameterChanges); ok && p != nil && p.Name != "" {
				seg = p.Name
			}
			if _, leaf := el.Interface().(*wcmodel.Change); leaf {
				w.walk(el, ptr, object)
				continue
			}
			w.walk(el, ptr+"/"+findings.EscapePointerToken(seg), object)
		}
	case reflect.Map:
		iter := v.MapRange()
		for iter.Next() {
			w.walk(iter.Value(), ptr+"/"+findings.EscapePointerToken(fmt.Sprint(iter.Key().Interface())), object)
		}
	}
}

func (w *walker) add(c *wcmodel.Change, ptr, object string) {
	action := changes.ActionModified
	switch c.ChangeType {
	case wcmodel.PropertyAdded, wcmodel.ObjectAdded:
		action = changes.ActionAdded
	case wcmodel.PropertyRemoved, wcmodel.ObjectRemoved:
		action = changes.ActionRemoved
	}
	property := propertyKind(object, c.Property)
	pointer := ptr
	if c.Property != "" {
		pointer += "/" + findings.EscapePointerToken(c.Property)
	}
	// An added or removed schema property, or required entry, is named by
	// its value.
	if object == "schema" && (c.Property == "properties" || c.Property == "required") && action != changes.ActionModified {
		if name := firstNonEmpty(c.New, c.Original); name != "" {
			pointer += "/" + findings.EscapePointerToken(name)
		}
	}
	doc := w.after
	if action == changes.ActionRemoved {
		doc = w.before
	}
	kind := changes.Kind(object, property, action)
	if c.Property == "parameters" && action != changes.ActionModified && c.Original == "" && c.New == "" {
		// libopenapi reports a whole parameter list as one change with no
		// value: report each parameter, as it does for a partial list.
		if params := parameterList(doc, pointer); len(params) > 0 {
			for _, p := range params {
				breaking := c.Breaking
				if action == changes.ActionAdded {
					breaking = p.required
				}
				named := *c
				named.Original, named.New = p.name, p.name
				w.append(changes.New(kind, pointer, breaking, message(&named, action)), doc)
			}
			return
		}
	}
	ch := changes.New(kind, pointer, c.Breaking, message(c, action))
	if ch.Breaking && object == "schema" && c.Property == "required" && w.safeRequired(doc, pointer, action) {
		ch.Breaking = false
		ch.Level = contract.ChangeLevelWarn
	}
	w.append(ch, doc)
}

// append adds ch, exempting a breaking change in an unstable operation.
func (w *walker) append(ch contract.Change, doc map[string]any) {
	if ch.Breaking {
		if level := unstableLevel(doc, ch.Pointer); level != "" {
			ch.Breaking = false
			ch.Level = contract.ChangeLevelWarn
			ch.Stability = StabilityExtension + ": " + level
		}
	}
	w.out = append(w.out, ch)
}

// safeRequired reports whether a required entry added to or removed from
// the schema at pointer cannot break clients: added where the client only
// reads the schema, or removed where it only sends it.
func (w *walker) safeRequired(doc map[string]any, pointer, action string) bool {
	if doc == nil {
		return false
	}
	cache := &w.afterDirs
	if action == changes.ActionRemoved {
		cache = &w.beforeDirs
	}
	if *cache == nil {
		*cache = directions(doc)
	}
	dirs := *cache
	switch pointerDirection(doc, dirs, pointer) {
	case dirResponse:
		return action == changes.ActionAdded
	case dirRequest:
		return action == changes.ActionRemoved
	}
	return false
}

type namedParam struct {
	name     string
	required bool
}

// parameterList returns the parameters of the list at pointer in doc, each
// named from its local $ref target when it has one.
func parameterList(doc map[string]any, pointer string) []namedParam {
	list, _ := lookup(doc, pointer).([]any)
	out := make([]namedParam, 0, len(list))
	for _, v := range list {
		p, _ := v.(map[string]any)
		if ref, ok := p["$ref"].(string); ok {
			target, _ := lookup(doc, strings.TrimPrefix(ref, "#")).(map[string]any)
			if target == nil {
				out = append(out, namedParam{name: unescape(ref[strings.LastIndex(ref, "/")+1:])})
				continue
			}
			p = target
		}
		name, _ := p["name"].(string)
		required, _ := p["required"].(bool)
		out = append(out, namedParam{name: name, required: required})
	}
	return out
}

// propertyKind is the property segment of a change kind. Keys that are
// names rather than fixed fields (paths, methods, status codes, extension
// keys) are replaced by what they name, so kinds stay a small, fixed set.
func propertyKind(object, property string) string {
	switch {
	case property == "":
		return "value"
	case object == "paths" && strings.HasPrefix(property, "/"):
		return "path"
	case object == "pathItem" && httpMethods[strings.ToLower(property)]:
		return "operation"
	case object == "responses" && statusCode.MatchString(property):
		return "response"
	case strings.HasPrefix(property, "x-"):
		return "extension"
	}
	return property
}

func message(c *wcmodel.Change, action string) string {
	switch action {
	case changes.ActionAdded:
		if c.New != "" && c.New != c.Property {
			return fmt.Sprintf("added %s %q", c.Property, c.New)
		}
		return fmt.Sprintf("added %s", c.Property)
	case changes.ActionRemoved:
		if c.Original != "" && c.Original != c.Property {
			return fmt.Sprintf("removed %s %q", c.Property, c.Original)
		}
		return fmt.Sprintf("removed %s", c.Property)
	}
	return fmt.Sprintf("changed %s from %q to %q", c.Property, c.Original, c.New)
}

// unstableLevel returns the unstable x-stability-level that exempts the
// change at pointer, or "". A change inside an operation is exempt when the
// operation is unstable; a change to a whole path item is exempt when every
// operation in it is unstable.
func unstableLevel(doc map[string]any, pointer string) string {
	if doc == nil {
		return ""
	}
	rest, ok := strings.CutPrefix(pointer, "/paths/")
	if !ok {
		return ""
	}
	parts := strings.SplitN(rest, "/", 3)
	paths, _ := doc["paths"].(map[string]any)
	item, _ := paths[unescape(parts[0])].(map[string]any)
	if item == nil {
		return ""
	}
	if len(parts) >= 2 && httpMethods[parts[1]] {
		op, _ := item[parts[1]].(map[string]any)
		return stability(op)
	}
	if len(parts) == 1 {
		level := ""
		for m, v := range item {
			if !httpMethods[m] {
				continue
			}
			op, _ := v.(map[string]any)
			l := stability(op)
			if l == "" {
				return ""
			}
			level = l
		}
		return level
	}
	return ""
}

func stability(op map[string]any) string {
	s, _ := op[StabilityExtension].(string)
	s = strings.ToLower(strings.TrimSpace(s))
	for _, u := range UnstableLevels {
		if s == u {
			return s
		}
	}
	return ""
}

func unescape(tok string) string {
	return strings.ReplaceAll(strings.ReplaceAll(tok, "~1", "/"), "~0", "~")
}

// parseTree decodes a JSON or YAML document into a generic tree, or nil.
func parseTree(b []byte) map[string]any {
	j, err := spec.ToJSON(b)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(j, &m) != nil {
		return nil
	}
	return m
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
