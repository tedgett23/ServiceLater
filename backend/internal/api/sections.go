package api

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// The navigation's app sections (docs/apps-platform.md §9.6): one per installed app the caller can use, worked out
// here so the web keeps no list of apps.

// sectionTypeDTO is a record type a section lists.
type sectionTypeDTO struct {
	Type   string `json:"type"`
	Label  string `json:"label"`
	Plural string `json:"plural"`
}

// sectionLinkDTO is a page a section offers.
type sectionLinkDTO struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

// sectionNewDTO is what the section's New button does: file a record of Type, or open Href.
type sectionNewDTO struct {
	Label string `json:"label"`
	Type  string `json:"type,omitempty"`
	Href  string `json:"href,omitempty"`
}

// sectionDTO is one app's section.
type sectionDTO struct {
	App   string `json:"app"`
	Label string `json:"label"`
	// Icon is one of the icons apps may name (apps.Icons); box when the app names none.
	Icon  string `json:"icon"`
	Order int    `json:"order"`
	// Types are the app's record types the caller may read: the section's views (Mine, Open, …) list them. Empty
	// for a section of links only.
	Types []sectionTypeDTO `json:"types"`
	// Links are the pages the section offers that the caller may open.
	Links []sectionLinkDTO `json:"links"`
	// New is what the New button does in the section; absent when the caller may not make anything there.
	New *sectionNewDTO `json:"new,omitempty"`
}

// GET /sections: the app sections of the navigation the caller may use, in order. An app has one when the caller may
// read its record types, or open one of the pages its manifest offers; an app may hide its section (core-itsm).
func (h *handlers) listSections(w http.ResponseWriter, r *http.Request) {
	out := []sectionDTO{}
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		rows, err := q.ListTaskTypes(r.Context())
		if err != nil {
			return err
		}
		types := map[string]dbgen.TaskType{}
		for _, t := range rows {
			types[t.Type] = t
		}
		may := func(perm string) bool { return perm == "" || canName(p, perm) }
		for _, a := range h.apps.Apps() {
			m := a.Section
			if m == nil {
				m = &apps.NavSection{}
			}
			if m.Hidden {
				continue
			}
			s := sectionDTO{App: a.Name, Label: m.Label, Icon: cmp.Or(m.Icon, "box"), Order: m.Order, Types: []sectionTypeDTO{}, Links: []sectionLinkDTO{}}
			if s.Order == 0 {
				s.Order = apps.DefaultSectionOrder
			}
			var file string // the first type the caller may file here
			for _, name := range h.apps.AppTypes(a.Name) {
				t, ok := types[name]
				if !ok {
					continue
				}
				if p.Perms.CanRecord(authz.Read, name) {
					s.Types = append(s.Types, sectionTypeDTO{Type: name, Label: t.Label, Plural: t.Plural})
					if s.Label == "" {
						s.Label = t.Plural
					}
				}
				if file == "" && ((t.AnyoneMayFile && !t.FromCatalog) || p.Perms.CanRecord(authz.Create, name)) && !t.FromCatalog {
					file = name
				}
			}
			for _, l := range m.Links {
				if may(l.Permission) {
					s.Links = append(s.Links, sectionLinkDTO{Label: l.Label, Href: l.Href})
				}
			}
			if len(s.Types) == 0 && len(s.Links) == 0 {
				continue // nothing here for this person
			}
			switch {
			case m.New != nil && may(m.New.Permission):
				s.New = &sectionNewDTO{Label: m.New.Label, Href: m.New.Href}
			case m.New == nil && file != "" && len(s.Types) > 0:
				s.New = &sectionNewDTO{Label: "New " + strings.ToLower(types[file].Label), Type: file}
			}
			if s.Label == "" {
				s.Label = humanApp(a.Name)
			}
			out = append(out, s)
		}
		return nil
	}) {
		return
	}
	slices.SortStableFunc(out, func(a, b sectionDTO) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), strings.Compare(a.Label, b.Label))
	})
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// canName reports whether the caller holds a permission an app names: a catalog permission, or a record one.
func canName(p auth.Principal, perm string) bool {
	if verb, typ, ok := authz.ParseRecord(perm); ok {
		return p.Perms.CanRecord(verb, typ)
	}
	return p.Can(perm)
}

// humanApp is an app's name as words: change-management is "Change management".
func humanApp(name string) string {
	s := strings.ReplaceAll(name, "-", " ")
	return strings.ToUpper(s[:1]) + s[1:]
}
