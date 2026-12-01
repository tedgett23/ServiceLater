package workflowengine_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/servicelater/servicelater/backend/internal/workflow"
)

// finish runs one run's jobs until it stops moving (each job takes at most 25 steps, then hands the run back).
func (w *world) finish(t *testing.T, id uuid.UUID) {
	t.Helper()
	for range 10_000 {
		if ex := w.execution(t, id); ex.Status != workflow.Queued && ex.Status != workflow.Running {
			return
		}
		_ = w.run(id)
	}
	t.Fatal("the run did not finish")
}

// A pager: each pass takes the cursor the last one left, until there is nothing after it.
const pager = `  page:
    type: script
    script: |
      n = vars.get("cursor", 0)
      if n >= vars.get("last", 600):
          return {"next": "done"}
      return {"vars": {"next_cursor": n + 1, "seen": vars.get("seen", 0) + 1}}
    branches:
      done: done
    next: again
  again:
    type: repeat
    vars:
      cursor: =vars.next_cursor
      log: '={"pass": vars.next_cursor}'
    max: MAX
  done:
    type: end
`

// A repeat starts the run again from its start with its variables kept and set, as many passes as it takes: more
// steps in all than one run's backstop of 1,000, which counts one pass.
func TestARepeatPagesUntilItsScriptLeaves(t *testing.T) {
	w := setup(t)
	w.installWith(t, "house", housePerms, map[string]string{"pager": wf("pager", "page", strings.Replace(pager, "MAX", "1000", 1))}, nil)
	id := w.start(t, "house", "pager", w.agent)
	w.finish(t, id)
	ex := w.execution(t, id)
	if ex.Status != workflow.Done {
		t.Fatalf("%s: %s", ex.Status, ex.Error)
	}
	v := w.vars(t, id)
	if v["cursor"] != float64(600) || v["seen"] != float64(600) || v["iteration"] != float64(600) || ex.Iteration != 600 {
		t.Errorf("after 601 passes: cursor %v, seen %v, vars.iteration %v, iteration %d", v["cursor"], v["seen"], v["iteration"], ex.Iteration)
	}
	if log, _ := v["log"].(map[string]any); log["pass"] != float64(600) {
		t.Errorf("a map set by the repeat: %v", v["log"])
	}
	if ex.StepsRun != 1202 { // 600 passes of page and again, then page and done
		t.Errorf("steps: %d", ex.StepsRun)
	}
}

// The pass after max fails the run, saying why.
func TestARepeatStopsAtItsMax(t *testing.T) {
	w := setup(t)
	w.installWith(t, "house", housePerms, map[string]string{"pager": wf("pager", "page", strings.Replace(pager, "MAX", "5", 1))}, nil)
	id := w.start(t, "house", "pager", w.agent)
	w.finish(t, id)
	ex := w.execution(t, id)
	if ex.Status != workflow.Failed || !strings.Contains(ex.Error, "the run made 5 passes") || ex.Iteration != 4 {
		t.Errorf("%s %d: %s", ex.Status, ex.Iteration, ex.Error)
	}
}

// Shards in parallel, pages in sequence: a foreach whose children repeat gets each child's variables back when its
// last pass ends.
func TestAForeachOfRepeatingRuns(t *testing.T) {
	w := setup(t)
	child := wf("child", "page", strings.Replace(strings.Replace(pager, "MAX", "100", 1), `vars.get("last", 600)`, `vars["item"]`, 1))
	parent := wf("parent", "each", "  each:\n    type: foreach\n    workflow: child\n    items: '[3, 7, 0]'\n    parallel: 3\n    next: done\n  done:\n    type: end\n")
	w.installWith(t, "house", housePerms, map[string]string{"child": child, "parent": parent}, nil)
	id := w.start(t, "house", "parent", w.agent)
	w.settle(t)
	if ex := w.execution(t, id); ex.Status != workflow.Done {
		t.Fatalf("%s: %s", ex.Status, ex.Error)
	}
	results, _ := w.vars(t, id)["each_results"].([]any)
	var seen []any
	for _, r := range results {
		seen = append(seen, r.(map[string]any)["seen"])
	}
	if len(seen) != 3 || seen[0] != float64(3) || seen[1] != float64(7) || seen[2] != nil {
		t.Errorf("each child's pages: %v", seen)
	}
}
