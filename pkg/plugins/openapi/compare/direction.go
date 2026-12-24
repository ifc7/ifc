package compare

import (
	"strings"
)

// direction says which way a schema's data flows: in requests the client
// sends, in responses the client reads, or both. Zero means unknown.
type direction uint8

const (
	dirRequest  direction = 1 << iota // sent by the client
	dirResponse                       // read by the client
	dirBoth     = dirRequest | dirResponse
)

// directions maps each local $ref target (such as /components/schemas/Pet)
// to the directions it is reached from, starting at the operations.
// Callbacks and webhooks count as both: their data flows the other way.
func directions(doc map[string]any) map[string]direction {
	d := &dirWalker{doc: doc, out: map[string]direction{}, seen: map[string]bool{}}
	paths, _ := doc["paths"].(map[string]any)
	for _, item := range paths {
		d.pathItem(item)
	}
	webhooks, _ := doc["webhooks"].(map[string]any)
	for _, item := range webhooks {
		d.visit(item, dirBoth)
	}
	return d.out
}

type dirWalker struct {
	doc  map[string]any
	out  map[string]direction
	seen map[string]bool
}

func (d *dirWalker) pathItem(v any) {
	item, _ := v.(map[string]any)
	if ref, ok := item["$ref"].(string); ok {
		item, _ = d.resolve(ref).(map[string]any)
	}
	d.visit(item["parameters"], dirRequest)
	for m, op := range item {
		if !httpMethods[m] {
			continue
		}
		op, _ := op.(map[string]any)
		d.visit(op["parameters"], dirRequest)
		d.visit(op["requestBody"], dirRequest)
		d.visit(op["responses"], dirResponse)
		d.visit(op["callbacks"], dirBoth)
	}
}

// visit marks every local $ref under v with dir and follows it.
func (d *dirWalker) visit(v any, dir direction) {
	switch n := v.(type) {
	case map[string]any:
		if ref, ok := n["$ref"].(string); ok {
			d.follow(ref, dir)
		}
		for _, child := range n {
			d.visit(child, dir)
		}
	case []any:
		for _, child := range n {
			d.visit(child, dir)
		}
	}
}

func (d *dirWalker) follow(ref string, dir direction) {
	target, ok := strings.CutPrefix(ref, "#")
	if !ok || !strings.HasPrefix(target, "/") {
		return // external or invalid: we cannot see where it goes
	}
	d.out[target] |= dir
	key := target + "\x00" + string(rune('0'+dir))
	if d.seen[key] {
		return
	}
	d.seen[key] = true
	d.visit(lookup(d.doc, target), dir)
}

func (d *dirWalker) resolve(ref string) any {
	target, ok := strings.CutPrefix(ref, "#")
	if !ok {
		return nil
	}
	return lookup(d.doc, target)
}

// pointerDirection is the direction of the value at pointer in doc: from
// its place under an operation, or from how its component is reached.
func pointerDirection(doc map[string]any, dirs map[string]direction, pointer string) direction {
	parts := strings.Split(strings.TrimPrefix(pointer, "/"), "/")
	switch {
	case len(parts) >= 3 && parts[0] == "components":
		return dirs["/"+strings.Join(parts[:3], "/")]
	case len(parts) >= 1 && parts[0] == "webhooks":
		return dirBoth
	case len(parts) >= 3 && parts[0] == "paths":
		rest := parts[2:]
		if httpMethods[rest[0]] {
			rest = rest[1:]
		}
		if len(rest) == 0 {
			return 0
		}
		switch rest[0] {
		case "parameters", "requestBody":
			return dirRequest
		case "responses":
			return dirResponse
		case "callbacks":
			return dirBoth
		}
	}
	return 0
}

// lookup returns the value at a JSON Pointer in doc, or nil.
func lookup(doc map[string]any, pointer string) any {
	var cur any = doc
	if pointer == "" || pointer == "/" {
		return cur
	}
	for _, tok := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
		tok = unescape(tok)
		switch n := cur.(type) {
		case map[string]any:
			cur = n[tok]
		case []any:
			i := 0
			for _, r := range tok {
				if r < '0' || r > '9' {
					return nil
				}
				i = i*10 + int(r-'0')
			}
			if tok == "" || i >= len(n) {
				return nil
			}
			cur = n[i]
		default:
			return nil
		}
	}
	return cur
}
