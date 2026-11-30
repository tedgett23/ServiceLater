package api

import "github.com/servicelater/servicelater/backend/internal/apps"

// definitionOf finds a definition of a kind and name among the compiled app's. Every Studio editor (workflows, forms,
// catalog items, SLA hours, rules) looks its subject up with it. It finds nothing while the app does not compile.
func (s *studioApp) definitionOf(kind, name string) (apps.Definition, bool) {
	if s.compiled == nil {
		return apps.Definition{}, false
	}
	for _, d := range s.compiled.Definitions {
		if d.Kind == kind && d.Name == name {
			return d, true
		}
	}
	return apps.Definition{}, false
}
