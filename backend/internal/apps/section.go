package apps

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Icons are the icons an app may name for its navigation section and its catalog items: a fixed, curated set drawn
// by the web (web/src/lib/icons.ts, TestIconsMatchTheWeb), so nothing is ever loaded from an app and every icon is in
// one style.
var Icons = []string{
	"alert", "arrows", "inbox", "bug", "checklist", "book", "database", "calendar",
	"laptop", "phone", "monitor", "printer", "software", "server", "network", "globe",
	"key", "lock", "shield", "person", "people", "building", "briefcase", "box",
	"truck", "receipt", "chart", "wrench", "lightbulb", "heart", "question",
}

// CatalogIcons are the icons a catalog item may have: the same set.
var CatalogIcons = Icons

// NavSection is how an app appears in the navigation (docs/apps-platform.md §9.6). Every app whose record types someone
// may read gets a section on its own, named by its first type's plural; app.yaml's section: block may give it a
// label, an icon and an order, links to pages (for apps whose records are not record types, such as knowledge
// articles), and what its New button does. hidden: true gives it none (core-itsm, which is plumbing).
type NavSection struct {
	Label  string        `yaml:"label" json:"label,omitempty"`
	Icon   string        `yaml:"icon" json:"icon,omitempty"`
	Order  int           `yaml:"order" json:"order,omitempty"`
	Hidden bool          `yaml:"hidden" json:"hidden,omitempty"`
	Links  []SectionLink `yaml:"links" json:"links,omitempty"`
	// New is what the New button does in the section, instead of filing the section's first type: a page to open.
	New *SectionLink `yaml:"new" json:"new,omitempty"`
}

// SectionLink is a page in ServiceLater a section offers, shown to those holding Permission (to everyone when empty).
type SectionLink struct {
	Label      string `yaml:"label" json:"label"`
	Href       string `yaml:"href" json:"href"`
	Permission string `yaml:"permission" json:"permission,omitempty"`
}

const (
	maxSectionLinks = 8
	maxSectionLabel = 40
	// DefaultSectionOrder places a section that names no order after those that do, by label.
	DefaultSectionOrder = 500
)

// A section's links are pages of ServiceLater: a path, never another site.
var sectionHrefRE = regexp.MustCompile(`^/[A-Za-z0-9_\-./?=&%]*$`)

func (s *NavSection) check(p *Problems) {
	const file = "app.yaml"
	if utf8.RuneCountInString(s.Label) > maxSectionLabel {
		p.add(file, "section: label must be at most %d characters", maxSectionLabel)
	}
	if s.Icon != "" && !slices.Contains(Icons, s.Icon) {
		p.add(file, "section: icon %q is not one of: %s", s.Icon, strings.Join(Icons, ", "))
	}
	if s.Order < 0 || s.Order > 1000 {
		p.add(file, "section: order must be from 0 to 1000")
	}
	if len(s.Links) > maxSectionLinks {
		p.add(file, "section: at most %d links", maxSectionLinks)
	}
	links := s.Links
	if s.New != nil {
		links = append(slices.Clone(links), *s.New)
	}
	for i, l := range links {
		what := fmt.Sprintf("section: links[%d]", i)
		if s.New != nil && i == len(links)-1 {
			what = "section: new"
		}
		switch {
		case strings.TrimSpace(l.Label) == "" || utf8.RuneCountInString(l.Label) > maxSectionLabel:
			p.add(file, "%s: a label of 1 to %d characters is required", what, maxSectionLabel)
		case !sectionHrefRE.MatchString(l.Href) || strings.HasPrefix(l.Href, "//"):
			p.add(file, "%s: href must be a page of ServiceLater, such as /kb, not %q", what, l.Href)
		}
		if l.Permission != "" {
			if msg := checkPermission(l.Permission); msg != "" {
				p.add(file, "%s: permission: %s", what, msg)
			}
		}
	}
}
