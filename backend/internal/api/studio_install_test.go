package api

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/servicelater/servicelater/backend/internal/dbtest"
)

// Regressed: every Studio editor's install failed with "the workflow cannot be saved", so undoing a form edit
// reported a workflow failure. The caller now words the operation.
func TestStudioInstallFailuresNameTheOperation(t *testing.T) {
	h := &handlers{pool: dbtest.Pool(t)}
	for _, what := range []string{"the form cannot be saved", "the change cannot be undone"} {
		_, err := h.installStudio(httptest.NewRequestWithContext(context.Background(), "PUT", "/", nil), "no-such-app", "forms/incident.yaml", nil, what)
		var pe *problemsError
		if !errors.As(err, &pe) || pe.msg != what {
			t.Errorf("want a failure headed %q, got %v", what, err)
		}
	}
}
