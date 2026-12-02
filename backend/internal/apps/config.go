package apps

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// App settings (docs/apps-platform.md §7.9): what an app declares in its manifest's config, set per instance under
// Admin -> Connections. Secrets are kept encrypted and only ever sent by http.request steps; every other setting is
// read by the app's workflows and their scripts as config.<key>, from the registry (so reading one costs nothing).

var configKeyRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

const maxConfigText = 2000

// Secret reports whether the setting is a secret.
func (c ConfigItem) Secret() bool { return c.Type == "secret" }

// Check normalises a value for the setting: text (at most 2,000 characters), true or false, or a whole number. Text
// is trimmed; a number may arrive as JSON's float or as text.
func (c ConfigItem) Check(v any) (any, error) {
	switch c.Type {
	case "string":
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("%s is text", c.Key)
		}
		s = strings.TrimSpace(s)
		if utf8.RuneCountInString(s) > maxConfigText {
			return nil, fmt.Errorf("%s is at most %d characters", c.Key, maxConfigText)
		}
		return s, nil
	case "bool":
		b, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("%s is true or false", c.Key)
		}
		return b, nil
	case "int":
		switch n := v.(type) {
		case int:
			return int64(n), nil
		case int64:
			return n, nil
		case float64:
			if n == math.Trunc(n) && math.Abs(n) < 1<<53 {
				return int64(n), nil
			}
		case json.Number:
			if i, err := n.Int64(); err == nil {
				return i, nil
			}
		case string:
			if i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
				return i, nil
			}
		}
		return nil, fmt.Errorf("%s is a whole number", c.Key)
	}
	return nil, fmt.Errorf("%s is a secret: it is set apart and never read back", c.Key)
}

// ConfigValues are an app's settings as its workflows read them: every non-secret setting it declares, with the
// value stored for it (stored, by key, as JSON), else its default, else nil. A stored value the setting no longer
// accepts (its type changed) reads as the default.
func ConfigValues(items []ConfigItem, stored map[string][]byte) map[string]any {
	out := map[string]any{}
	for _, c := range items {
		if c.Secret() {
			continue
		}
		var v any
		if c.Default != nil {
			v, _ = c.Check(c.Default)
		}
		if raw, ok := stored[c.Key]; ok {
			var x any
			if json.Unmarshal(raw, &x) == nil {
				if checked, err := c.Check(x); err == nil {
					v = checked
				}
			}
		}
		out[c.Key] = v
	}
	return out
}
