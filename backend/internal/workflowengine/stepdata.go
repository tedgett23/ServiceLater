package workflowengine

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
)

// What each step saw and did is kept with its row (workflow_steps.vars_in and vars_out, migration 00008_workflows) for
// the builder's step window and the run viewer: the variables a step changed, and on the first step of each pass all of
// them. A run's variables may come to a megabyte (an HTTP answer), so values are trimmed: past valueBudget a value keeps
// its first items or characters, wrapped as {"$trimmed": {...}, "$value": part}; past stepBudget for one step, only the
// note that it was there.
const (
	valueBudget = 16 << 10
	stepBudget  = 256 << 10
	textKeep    = 2000
)

// TrimmedKey marks a value that was cut down to be kept (the API and the web read it).
const TrimmedKey = "$trimmed"

// stepChanges is what a step did to the run's variables: each one it added or changed, and each it removed as null.
// Values are compared by identity first (most steps leave a large answer exactly as it was), then by their JSON.
func stepChanges(before, after map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range after {
		if old, ok := before[k]; ok && same(old, v) {
			continue
		}
		out[k] = v
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			out[k] = nil
		}
	}
	return out
}

func same(a, b any) bool {
	ra, rb := reflect.ValueOf(a), reflect.ValueOf(b)
	if ra.Kind() != rb.Kind() {
		return false
	}
	switch ra.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Map, reflect.Slice:
		// The same map or list the step was given: steps make new values rather than change one in place.
		if ra.Len() == rb.Len() && ra.Pointer() == rb.Pointer() {
			return true
		}
	}
	ja, ea := json.Marshal(a)
	jb, eb := json.Marshal(b)
	return ea == nil && eb == nil && bytes.Equal(ja, jb)
}

// keepVars encodes variables to be kept with a step row, each value trimmed, nil for none.
func keepVars(vars map[string]any) []byte {
	if vars == nil {
		return nil
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out, used := map[string]any{}, 0
	for _, k := range keys {
		raw, err := json.Marshal(vars[k])
		if err != nil {
			continue
		}
		v := any(json.RawMessage(raw))
		switch {
		case used >= stepBudget:
			v = trimmedNote(vars[k], len(raw), nil)
		case len(raw) > valueBudget:
			v = trim(vars[k], len(raw))
		}
		out[k] = v
		used += min(len(raw), valueBudget)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return []byte("{}")
	}
	return b
}

// trim cuts a large value down to about valueBudget: a list or map keeps its first entries, text its first characters.
func trim(v any, size int) any {
	switch x := v.(type) {
	case string:
		r := []rune(x)
		return trimmedNote(v, size, string(r[:min(len(r), textKeep)]))
	case []any:
		part, used := []any{}, 0
		for _, item := range x {
			raw, _ := json.Marshal(item)
			if used+len(raw) > valueBudget {
				break
			}
			part, used = append(part, item), used+len(raw)
		}
		return trimmedNote(v, size, part)
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		part, used := map[string]any{}, 0
		for _, k := range keys {
			raw, _ := json.Marshal(x[k])
			if len(raw) > valueBudget/2 {
				part[k] = trim(x[k], len(raw))
				used += valueBudget / 8
				continue
			}
			if used+len(raw) > valueBudget {
				break
			}
			part[k], used = x[k], used+len(raw)
		}
		return trimmedNote(v, size, part)
	}
	return trimmedNote(v, size, nil)
}

func trimmedNote(v any, size int, part any) map[string]any {
	note := map[string]any{"bytes": size}
	switch x := v.(type) {
	case []any:
		note["items"] = len(x)
	case map[string]any:
		note["items"] = len(x)
	case string:
		note["chars"] = len([]rune(x))
	}
	out := map[string]any{TrimmedKey: note}
	if part != nil {
		out["$value"] = part
	}
	return out
}
