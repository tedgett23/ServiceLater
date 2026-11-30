package expr

import "testing"

func cached(e *Env) (n int) {
	e.cache.Range(func(_, _ any) bool { n++; return true })
	return n
}

// Previews are expressions an editor tries and never saves: they must not pile up in the compiled-program cache.
func TestPreviewsAreNotKept(t *testing.T) {
	env, err := buildEnv(kindRule, nil)
	if err != nil {
		t.Fatal(err)
	}
	before := cached(env)
	for _, src := range []string{`record.priority == 1`, `record.priority == 2`, `record.priority == 3`} {
		p, err := env.Preview(src)
		if err != nil || p == nil {
			t.Fatalf("%s: %v", src, err)
		}
	}
	if _, err := env.Preview(`record.priority ==`); err == nil {
		t.Error("a broken preview is still reported")
	}
	if n := cached(env); n != before {
		t.Errorf("previews left %d cached programs", n-before)
	}
	if _, err := env.Compile(`record.priority == 1`); err != nil {
		t.Fatal(err)
	}
	if n := cached(env); n != before+1 {
		t.Errorf("an installed definition is still reused: %d new entries", n-before)
	}
}
