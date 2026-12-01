package api_test

import (
	"strings"
	"testing"
)

// Three passes of a step that sets a counter and a large list, a repeat between them.
const counter = `  first:
    type: script
    script: |
      n = vars.get("n", 0) + 1
      out = {"vars": {"n": n, "big": ["row %d" % i for i in range(3000)]}}
      if n >= 3:
          out["next"] = "done"
      return out
    branches: { done: done }
    next: again
  again:
    type: repeat
    vars: { note: '="pass " + string(vars.n)' }
  done:
    type: end
`

type stepData struct {
	RunID     string         `json:"run_id"`
	Seq       int            `json:"seq"`
	StepID    string         `json:"step_id"`
	Outcome   string         `json:"outcome"`
	Pass      int            `json:"pass"`
	Recorded  bool           `json:"recorded"`
	In        map[string]any `json:"in"`
	Out       map[string]any `json:"out"`
	Reference string         `json:"reference"`
}

// Each step keeps what it changed, and the first of each pass every variable, so the viewer and the builder can show
// what any step started with and what it did. Large values come trimmed, saying how large they were.
func TestEachStepShowsTheVariablesItSawAndChanged(t *testing.T) {
	h, pool, reg := setupApps(t)
	installFlows(t, pool, reg, map[string]string{"counter": wfSrc("counter", "first", counter)},
		map[string]string{"start": strings.ReplaceAll(startOnCreate, "triage", "counter")})
	agent := newActor(t, h, pool, "agent@x.test", "agent")
	lena := newActor(t, h, pool, "lena@x.test", "end_user")
	startFlowWorker(t, pool, reg)

	tk := decodeBody[ticket](t, agent.do(h, "POST", "/api/v1/tickets", `{"title":"Count"}`))
	var r run
	waitFor(t, "the workflow to finish", func() bool {
		l := decodeBody[runList](t, agent.do(h, "GET", "/api/v1/workflow-runs?ticket="+tk.ID, ""))
		if len(l.Items) != 1 {
			return false
		}
		r = l.Items[0]
		return r.Status == "done"
	})
	if r.StepsRun != 6 {
		t.Fatalf("steps: %d", r.StepsRun)
	}
	step := func(seq string) stepData {
		t.Helper()
		w := agent.do(h, "GET", "/api/v1/workflow-runs/"+r.ID+"/steps/"+seq, "")
		expect(t, w, 200, "step "+seq)
		return decodeBody[stepData](t, w)
	}

	first := step("1")
	if !first.Recorded || first.StepID != "first" || first.Pass != 1 || len(first.In) != 0 || first.Out["n"] != float64(1) {
		t.Errorf("step 1: %+v", first)
	}
	big, _ := first.Out["big"].(map[string]any)
	note, _ := big["$trimmed"].(map[string]any)
	part, _ := big["$value"].([]any)
	if note["items"] != float64(3000) || len(part) == 0 || len(part) >= 3000 || part[0] != "row 0" {
		t.Errorf("a large list comes trimmed: %v, %d items kept", note, len(part))
	}

	// The second pass begins with the first's variables, the repeat's and the pass number.
	third := step("3")
	if third.Pass != 2 || third.In["n"] != float64(1) || third.In["note"] != "pass 1" || third.In["iteration"] != float64(1) ||
		third.Out["n"] != float64(2) {
		t.Errorf("step 3: pass %d, in %v, out %v", third.Pass, keysOf(third.In), third.Out["n"])
	}
	// The repeat leaves the big list as it was: what it changed is only what it set.
	again := step("4")
	if again.In["n"] != float64(2) || again.Out["note"] != "pass 2" || again.Out["iteration"] != float64(2) || len(again.Out) != 2 {
		t.Errorf("step 4: in n %v, out %v", again.In["n"], again.Out)
	}

	// The builder asks for the newest visit to a step.
	w := agent.do(h, "GET", "/api/v1/workflows/house-flows/counter/steps/first/last", "")
	expect(t, w, 200, "last visit")
	last := decodeBody[stepData](t, w)
	if last.Seq != 5 || last.Pass != 3 || last.In["n"] != float64(2) || last.RunID != r.ID || last.Reference == "" {
		t.Errorf("last visit: %+v", last)
	}
	expect(t, agent.do(h, "GET", "/api/v1/workflows/house-flows/counter/steps/nowhere/last", ""), 404, "a step no run reached")
	expect(t, agent.do(h, "GET", "/api/v1/workflow-runs/"+r.ID+"/steps/99", ""), 404, "no such step")
	expect(t, lena.do(h, "GET", "/api/v1/workflow-runs/"+r.ID+"/steps/1", ""), 403, "a requester")
	expect(t, lena.do(h, "GET", "/api/v1/workflows/house-flows/counter/steps/first/last", ""), 403, "a requester, last visit")

	// What starts the workflow is on its definition.
	def := decodeBody[struct {
		StartedBy []struct{ Kind, Name string } `json:"started_by"`
	}](t, agent.do(h, "GET", "/api/v1/workflows/house-flows/counter", ""))
	if len(def.StartedBy) != 1 || def.StartedBy[0].Kind != "rule" || def.StartedBy[0].Name != "counter-new" {
		t.Errorf("started by: %+v", def.StartedBy)
	}
}

func keysOf(m map[string]any) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	return out
}
