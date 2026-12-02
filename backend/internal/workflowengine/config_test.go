package workflowengine_test

import (
	"context"
	"strings"
	"testing"

	"github.com/servicelater/servicelater/backend/internal/workflow"
)

// An app's settings (its manifest's config, secrets left out) are read by its workflows as config.<key>: in
// expressions, in script steps, and at the top of a script file they load (as servicenow-sync builds its host). A
// setting reads its default until an admin sets it, and a change counts from the next run.
func TestWorkflowsReadTheirAppsSettings(t *testing.T) {
	w := setup(t)
	config := `config:
  - key: instance
    label: Instance
    type: string
    default: dev1.example.com
  - key: page_size
    label: Page size
    type: int
    default: 100
  - key: token
    label: Token
    type: secret
permissions: [records:read:incident, records:update:incident, comments:internal]
`
	files := map[string]string{
		"scripts/net.star": "HOST = \"https://\" + config.instance\n",
		"workflows/show.yaml": wf("show", "s",
			"  s:\n    type: script\n    script: |\n      load(\"net.star\", \"HOST\")\n      comment(record, \"%s %d %s\" % (HOST, config.page_size, hasattr(config, \"token\")))\n    next: c\n"+
				"  c:\n    type: comment.add\n    body: '=\"expr \" + config.instance + \" \" + string(config.page_size)'\n    next: done\n  done:\n    type: end\n"),
	}
	w.installManifest(t, "settled", config, files)
	id := w.start(t, "settled", "show", w.agent)
	w.settle(t)
	if ex := w.execution(t, id); ex.Status != workflow.Done {
		t.Fatalf("run: %s %s", ex.Status, ex.Error)
	}
	if got := strings.Join(w.comments(t), " | "); got != "https://dev1.example.com 100 False | expr dev1.example.com 100" {
		t.Errorf("defaults: %s", got)
	}

	if _, err := w.pool.Exec(context.Background(), `INSERT INTO app_config (app_name, key, value) VALUES ('settled', 'instance', '"acme.example.com"')`); err != nil {
		t.Fatal(err)
	}
	if err := w.reg.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	w.start(t, "settled", "show", w.agent)
	w.settle(t)
	if got := strings.Join(w.comments(t), " | "); !strings.HasSuffix(got, "https://acme.example.com 100 False | expr acme.example.com 100") {
		t.Errorf("set here: %s", got)
	}
}
