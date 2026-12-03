package script

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	sltime "go.starlark.net/lib/time"
	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"

	"github.com/servicelater/servicelater/backend/internal/expr"
)

// host is one run's built-ins: what the script may read and ask for.
type host struct {
	ctx  context.Context
	env  Env
	res  *Result
	prog *Program
	// err is a fault on our side (the reader failed), reported instead of the script's error it caused.
	err error
}

func (h *host) predeclared() starlark.StringDict {
	d := starlark.StringDict{
		"record":   starlark.None,
		"vars":     starlark.NewDict(0),
		"user":     starlark.None,
		"now":      sltime.Time(h.env.Now),
		"children": starlark.NewBuiltin("children", h.children),
		"get":      starlark.NewBuiltin("get", h.get),
		"count":    starlark.NewBuiltin("count", h.count),
		// find_person and find_group, not person and group: group('name') is the expressions' list of members, and a
		// find_ name says it looks something up and may find nothing (None).
		"find_person":       starlark.NewBuiltin("find_person", h.findPerson),
		"find_group":        starlark.NewBuiltin("find_group", h.findGroup),
		"in_group":          starlark.NewBuiltin("in_group", h.inGroup),
		"row":               starlark.NewBuiltin("row", h.row),
		"find_row":          starlark.NewBuiltin("find_row", h.findRow),
		"organization":      starlark.NewBuiltin("organization", h.organization),
		"find_organization": starlark.NewBuiltin("find_organization", h.findOrganization),
		"put_organization":  starlark.NewBuiltin("put_organization", h.putOrganization),
		"share":             starlark.NewBuiltin("share", h.share),
		"put_row":           starlark.NewBuiltin("put_row", h.putRow),
		"put_group":         starlark.NewBuiltin("put_group", h.putGroup),
		"put_person":        starlark.NewBuiltin("put_person", h.putPerson),
		"add_member":        starlark.NewBuiltin("add_member", h.addMember),
		"update":            starlark.NewBuiltin("update", h.update),
		"create":            starlark.NewBuiltin("create", h.create),
		"comment":           starlark.NewBuiltin("comment", h.comment),
		"abort":             starlark.NewBuiltin("abort", h.abort),
	}
	for k, v := range modules {
		d[k] = v
	}
	if h.env.Record != nil {
		d["record"] = recordValue(h.env.Record)
	}
	if h.env.User != nil {
		d["user"] = structOf(reflect.ValueOf(*h.env.User))
	}
	if h.env.Vars != nil {
		v, _ := toStarlark(h.env.Vars)
		d["vars"] = v
	}
	// config.<key>: the app's settings, None while one is unset. A key the app does not declare is an error.
	cfg := starlark.StringDict{}
	for k, v := range h.env.Config {
		sv, err := toStarlark(v)
		if err != nil {
			sv = starlark.None
		}
		cfg[k] = sv
	}
	d["config"] = starlarkstruct.FromStringDict(starlark.String("config"), cfg)
	if h.env.Now.IsZero() {
		d["now"] = sltime.Time(time.Now())
	}
	for _, v := range d {
		v.Freeze()
	}
	return d
}

// recordValue is a record as a script reads it: record.title, record.fields.category, record.cis[0].name.
func recordValue(r *expr.Record) starlark.Value { return structOf(reflect.ValueOf(*r)) }

// structOf turns a struct with cel tags into a read-only Starlark struct of the same names.
func structOf(v reflect.Value) starlark.Value {
	t := v.Type()
	d := starlark.StringDict{}
	for i := range t.NumField() {
		name := t.Field(i).Tag.Get("cel")
		if name == "" || !t.Field(i).IsExported() {
			continue
		}
		d[name] = valueOf(v.Field(i))
	}
	return starlarkstruct.FromStringDict(starlarkstruct.Default, d)
}

func valueOf(v reflect.Value) starlark.Value {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return starlark.None
		}
		return valueOf(v.Elem())
	case reflect.Struct:
		if t, ok := v.Interface().(time.Time); ok {
			if t.IsZero() {
				return starlark.None
			}
			return sltime.Time(t)
		}
		return structOf(v)
	case reflect.Slice:
		out := make([]starlark.Value, v.Len())
		for i := range v.Len() {
			out[i] = valueOf(v.Index(i))
		}
		return starlark.NewList(out)
	case reflect.Map:
		x, _ := toStarlark(v.Interface())
		return x
	}
	x, err := toStarlark(v.Interface())
	if err != nil {
		return starlark.None
	}
	return x
}

// toStarlark converts a value as Go holds it (JSON-like) into Starlark.
func toStarlark(x any) (starlark.Value, error) {
	switch v := x.(type) {
	case nil:
		return starlark.None, nil
	case string:
		return starlark.String(v), nil
	case bool:
		return starlark.Bool(v), nil
	case int:
		return starlark.MakeInt(v), nil
	case int64:
		return starlark.MakeInt64(v), nil
	case float64:
		if v == float64(int64(v)) && v < 1<<53 && v > -(1<<53) {
			return starlark.MakeInt64(int64(v)), nil
		}
		return starlark.Float(v), nil
	case interface{ Int64() (int64, error) }: // json.Number
		if n, err := v.Int64(); err == nil {
			return starlark.MakeInt64(n), nil
		}
		return starlark.String(fmt.Sprint(v)), nil
	case time.Time:
		return sltime.Time(v), nil
	case []any:
		out := make([]starlark.Value, len(v))
		for i, e := range v {
			s, err := toStarlark(e)
			if err != nil {
				return nil, err
			}
			out[i] = s
		}
		return starlark.NewList(out), nil
	case []string:
		out := make([]starlark.Value, len(v))
		for i, e := range v {
			out[i] = starlark.String(e)
		}
		return starlark.NewList(out), nil
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		d := starlark.NewDict(len(v))
		for _, k := range keys {
			s, err := toStarlark(v[k])
			if err != nil {
				return nil, err
			}
			_ = d.SetKey(starlark.String(k), s)
		}
		return d, nil
	}
	return nil, fmt.Errorf("cannot hand a %T to a script", x)
}

// toGo converts what a script gives back into JSON-like Go: text, int64, float64, bool, nil, lists and maps.
func toGo(v starlark.Value) (any, error) {
	switch x := v.(type) {
	case starlark.NoneType:
		return nil, nil
	case starlark.String:
		return string(x), nil
	case starlark.Bool:
		return bool(x), nil
	case starlark.Int:
		if n, ok := x.Int64(); ok {
			return n, nil
		}
		return nil, fmt.Errorf("the number %s is too big", x.BigInt().Text(10))
	case starlark.Float:
		return float64(x), nil
	case sltime.Time:
		return time.Time(x).UTC().Format(time.RFC3339), nil
	case *starlark.List:
		out := make([]any, x.Len())
		for i := range x.Len() {
			g, err := toGo(x.Index(i))
			if err != nil {
				return nil, err
			}
			out[i] = g
		}
		return out, nil
	case starlark.Tuple:
		out := make([]any, len(x))
		for i, e := range x {
			g, err := toGo(e)
			if err != nil {
				return nil, err
			}
			out[i] = g
		}
		return out, nil
	case *starlark.Dict:
		out := map[string]any{}
		for _, item := range x.Items() {
			k, ok := starlark.AsString(item[0])
			if !ok {
				return nil, fmt.Errorf("dict keys must be text, got %s", item[0].Type())
			}
			g, err := toGo(item[1])
			if err != nil {
				return nil, err
			}
			out[k] = g
		}
		return out, nil
	}
	return nil, fmt.Errorf("a %s cannot be kept", v.Type())
}

// recordID is the id of a record a built-in was given: a record from children()/get()/record, or its id or reference.
func (h *host) recordID(v starlark.Value) (string, error) {
	if s, ok := v.(*starlarkstruct.Struct); ok {
		id, err := s.Attr("id")
		if err == nil {
			if str, ok := starlark.AsString(id); ok && (str != "" || h.own(str)) {
				return str, nil // "" is the record being created, before it has an id
			}
		}
		return "", fmt.Errorf("that is not a record")
	}
	if s, ok := starlark.AsString(v); ok && s != "" {
		if h.env.Record != nil && (s == h.env.Record.ID || s == h.env.Record.Reference) {
			return h.env.Record.ID, nil
		}
		if NewRef(s) {
			for _, c := range h.res.Creates {
				if c.Ref == s {
					return s, nil
				}
			}
			return "", fmt.Errorf("%s is not a record this script created", s)
		}
		if h.env.Reader == nil {
			return "", fmt.Errorf("other records cannot be found here")
		}
		r, err := h.env.Reader.Get(h.ctx, s)
		if err != nil {
			h.err = err
			return "", err
		}
		if r == nil {
			return "", fmt.Errorf("there is no record %s, or it cannot be seen", s)
		}
		return r.ID, nil
	}
	return "", fmt.Errorf("give a record, or its reference")
}

func (h *host) own(id string) bool { return h.env.Record != nil && id == h.env.Record.ID }

func (h *host) effects() int { return h.res.Changes() }

// children(record, open=False): the records under one, as the script's runner may see them.
func (h *host) children(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var rec starlark.Value
	open := false
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "record", &rec, "open?", &open); err != nil {
		return nil, err
	}
	if h.env.Reader == nil {
		return nil, fmt.Errorf("children() is not available here")
	}
	id, err := h.recordID(rec)
	if err != nil {
		return nil, err
	}
	list, err := h.env.Reader.Children(h.ctx, id, open)
	if err != nil {
		h.err = err
		return nil, err
	}
	out := make([]starlark.Value, len(list))
	for i, r := range list {
		out[i] = recordValue(r)
	}
	return starlark.NewList(out), nil
}

// get(reference): a record by reference or id, or None.
func (h *host) get(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var ref string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "reference", &ref); err != nil {
		return nil, err
	}
	if h.env.Reader == nil {
		return nil, fmt.Errorf("get() is not available here")
	}
	r, err := h.env.Reader.Get(h.ctx, ref)
	if err != nil {
		h.err = err
		return nil, err
	}
	if r == nil {
		return starlark.None, nil
	}
	return recordValue(r), nil
}

// find_person(email): the active person with this address (any case) as a struct of id, name, email and role, or
// None: when there is none, when two share it, or when whoever the script runs as may not read the directory
// (users:read; in a workflow or async rule that is the app, so its manifest must list it). None either way, so a
// script cannot tell a person it may not see from one who does not exist.
func (h *host) findPerson(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var email string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "email", &email); err != nil {
		return nil, err
	}
	if h.env.Reader == nil {
		return nil, fmt.Errorf("find_person() is not available here")
	}
	u, err := h.env.Reader.Person(h.ctx, email)
	if err != nil {
		h.err = err
		return nil, err
	}
	if u == nil {
		return starlark.None, nil
	}
	return structOf(reflect.ValueOf(*u)), nil
}

// find_group(name): the group of that name (any case) as a struct of id, name and restricted, or None.
func (h *host) findGroup(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var name string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "name", &name); err != nil {
		return nil, err
	}
	if h.env.Reader == nil {
		return nil, fmt.Errorf("find_group() is not available here")
	}
	g, err := h.env.Reader.Group(h.ctx, name)
	if err != nil {
		h.err = err
		return nil, err
	}
	if g == nil {
		return starlark.None, nil
	}
	return structOf(reflect.ValueOf(*g)), nil
}

// in_group(name, user_id): whether the person is a member of the group of that name; False when either is unknown.
// An assignee must be in the record's assignment group, so a script checks this before setting both.
func (h *host) inGroup(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var name, userID string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "name", &name, "user_id", &userID); err != nil {
		return nil, err
	}
	if h.env.Reader == nil {
		return nil, fmt.Errorf("in_group() is not available here")
	}
	ok, err := h.env.Reader.InGroup(h.ctx, name, userID)
	if err != nil {
		h.err = err
		return nil, err
	}
	return starlark.Bool(ok), nil
}

// count(target, where): how many records match, as a rule's lookups count them. where maps a field to a value
// (equal) or to {"op": value}.
func (h *host) count(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var target string
	var where *starlark.Dict
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "target", &target, "where?", &where); err != nil {
		return nil, err
	}
	if h.env.Count == nil {
		return nil, fmt.Errorf("count() is not available here")
	}
	var filters []expr.Filter
	if where != nil {
		for _, item := range where.Items() {
			field, ok := starlark.AsString(item[0])
			if !ok {
				return nil, fmt.Errorf("count: fields are named by text")
			}
			if d, ok := item[1].(*starlark.Dict); ok {
				for _, op := range d.Items() {
					name, _ := starlark.AsString(op[0])
					val, err := toGo(op[1])
					if err != nil {
						return nil, err
					}
					filters = append(filters, expr.Filter{Field: field, Op: name, Value: val})
				}
				continue
			}
			val, err := toGo(item[1])
			if err != nil {
				return nil, err
			}
			filters = append(filters, expr.Filter{Field: field, Op: "eq", Value: val})
		}
	}
	n, err := h.env.Count(h.ctx, target, filters)
	if err != nil {
		return nil, fmt.Errorf("count: %w", err)
	}
	return starlark.MakeInt64(n), nil
}

// update(record, fields, comment=None, internal=False): change a record when the script ends. A "status" in fields
// moves it (through its lifecycle, guards and all); the rest are set as record.update sets them.
func (h *host) update(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var rec starlark.Value
	var fields *starlark.Dict
	var note starlark.Value = starlark.None
	var when starlark.Value = starlark.None
	internal := false
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "record", &rec, "fields", &fields, "comment?", &note, "internal?", &internal, "at?", &when); err != nil {
		return nil, err
	}
	id, err := h.recordID(rec)
	if err != nil {
		return nil, err
	}
	switch {
	case h.own(id) && !h.env.Allow.Own:
		return nil, fmt.Errorf("update() cannot change this record here")
	case !h.own(id) && !h.env.Allow.Others:
		return nil, fmt.Errorf("update() can only change the record this runs for here")
	case h.effects() >= maxEffects:
		return nil, fmt.Errorf("a script may make at most %d changes", maxEffects)
	}
	g, err := toGo(fields)
	if err != nil {
		return nil, err
	}
	u := Update{Record: id, Fields: g.(map[string]any), Internal: internal}
	if when != starlark.None {
		if u.At, err = changeTime(when); err != nil {
			return nil, err
		}
		if u.At != nil && !h.env.Allow.Others {
			return nil, fmt.Errorf("at= cannot be given here: a before rule's changes happen with the save they belong to")
		}
	}
	if s, ok := u.Fields["status"]; ok {
		status, ok := s.(string)
		if !ok {
			return nil, fmt.Errorf("status is the name of a status")
		}
		u.Status = status
		delete(u.Fields, "status")
	}
	if note != starlark.None {
		text, ok := starlark.AsString(note)
		if !ok {
			return nil, fmt.Errorf("comment is text")
		}
		if !h.own(id) || h.env.Allow.Comments {
			u.Comment = text
		} else {
			return nil, fmt.Errorf("a comment cannot be added here")
		}
	}
	h.res.Updates = append(h.res.Updates, u)
	return starlark.None, nil
}

// create(type, title, description="", fields={}, created_at=None, parent=None, assignment_group=None,
// assignee_id=None): file a record when the script ends,
// before its updates, as whoever the script runs as. It returns the record as it will start (its first status, no
// reference yet, created_at as updated_at), which update() and parent= take, so one step can bring in a page of an
// import: create the new ones, then update each. Only workflow steps may create.
func (h *host) create(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var typ, title, description string
	var fields *starlark.Dict
	var when, parent, group, assignee starlark.Value = starlark.None, starlark.None, starlark.None, starlark.None
	var quiet bool
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "type", &typ, "title", &title, "description?", &description,
		"fields?", &fields, "created_at?", &when, "parent?", &parent, "assignment_group?", &group, "assignee_id?", &assignee,
		"quiet?", &quiet); err != nil {
		return nil, err
	}
	switch {
	case !h.env.Allow.Create || h.env.Initial == nil:
		return nil, fmt.Errorf("create() is only available in a workflow's script step")
	case h.effects() >= maxEffects:
		return nil, fmt.Errorf("a script may make at most %d changes", maxEffects)
	case strings.TrimSpace(typ) == "":
		return nil, fmt.Errorf("create() needs the record type")
	}
	c := Create{Ref: fmt.Sprintf("%s%d", newPrefix, len(h.res.Creates)+1), Type: typ, Title: title, Description: description, Fields: map[string]any{},
		Quiet: quiet}
	if fields != nil {
		g, err := toGo(fields)
		if err != nil {
			return nil, err
		}
		c.Fields = g.(map[string]any)
	}
	if when != starlark.None {
		at, err := changeTime(when)
		if err != nil {
			return nil, fmt.Errorf("created_at: %w", err)
		}
		c.CreatedAt = at
	}
	if parent != starlark.None {
		id, err := h.recordID(parent)
		if err != nil {
			return nil, fmt.Errorf("parent: %w", err)
		}
		c.Parent = id
	}
	for _, x := range []struct {
		name string
		v    starlark.Value
		dst  *string
	}{{"assignment_group", group, &c.AssignmentGroup}, {"assignee_id", assignee, &c.AssigneeID}} {
		if x.v == starlark.None {
			continue
		}
		text, ok := starlark.AsString(x.v)
		if !ok {
			return nil, fmt.Errorf("%s is text", x.name)
		}
		*x.dst = text
	}
	h.res.Creates = append(h.res.Creates, c)
	updated := h.env.Now
	if c.CreatedAt != nil {
		updated = *c.CreatedAt
	}
	if updated.IsZero() {
		updated = time.Now()
	}
	fv, _ := toStarlark(c.Fields)
	return starlarkstruct.FromStringDict(starlarkstruct.Default, starlark.StringDict{
		"id": starlark.String(c.Ref), "reference": starlark.String(""), "type": starlark.String(typ),
		"title": starlark.String(title), "status": starlark.String(h.env.Initial(typ)),
		"assignment_group": starlark.String(c.AssignmentGroup), "assignee_id": starlark.String(c.AssigneeID),
		"updated_at": sltime.Time(updated), "created_at": sltime.Time(updated), "fields": fv,
	}), nil
}

// comment(record, text, internal=False): add a comment when the script ends.
func (h *host) comment(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var rec starlark.Value
	var text string
	internal := false
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "record", &rec, "text", &text, "internal?", &internal); err != nil {
		return nil, err
	}
	id, err := h.recordID(rec)
	if err != nil {
		return nil, err
	}
	switch {
	case h.own(id) && !h.env.Allow.Comments:
		return nil, fmt.Errorf("comment() is not available here")
	case !h.own(id) && !h.env.Allow.Others:
		return nil, fmt.Errorf("comment() can only comment on the record this runs for here")
	case h.effects() >= maxEffects:
		return nil, fmt.Errorf("a script may make at most %d changes", maxEffects)
	}
	h.res.Comments = append(h.res.Comments, Comment{Record: id, Body: text, Internal: internal})
	return starlark.None, nil
}

// row(table, id): a row of an app's table as a struct of id, name and fields (a dict), or None when there is none
// the runner may read (data:read:<table>). find_row(table, name) finds one by its name, any case.
func (h *host) row(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var table, id string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "table", &table, "id", &id); err != nil {
		return nil, err
	}
	return h.rowValue(b.Name(), func() (*expr.Row, error) { return h.env.Reader.Row(h.ctx, table, id) })
}

func (h *host) findRow(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var table, name string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "table", &table, "name", &name); err != nil {
		return nil, err
	}
	return h.rowValue(b.Name(), func() (*expr.Row, error) { return h.env.Reader.FindRow(h.ctx, table, name) })
}

// organization(id): the organization with that id (id, name, fields), or None; find_organization(name) by its name.
func (h *host) organization(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var id string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "id", &id); err != nil {
		return nil, err
	}
	return h.rowValue(b.Name(), func() (*expr.Row, error) { return h.env.Reader.Organization(h.ctx, id) })
}

func (h *host) findOrganization(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var name string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "name", &name); err != nil {
		return nil, err
	}
	return h.rowValue(b.Name(), func() (*expr.Row, error) { return h.env.Reader.FindOrganization(h.ctx, name) })
}

// put_organization(name, fields={}): add an organization, or bring the one of that name (any case) up to date with
// fields (the fields apps add to organizations). Needs organizations:manage.
func (h *host) putOrganization(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var name string
	var fields starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "name", &name, "fields?", &fields); err != nil {
		return nil, err
	}
	if err := h.directory(b.Name()); err != nil {
		return nil, err
	}
	f, err := fieldsArg(b.Name(), fields)
	if err != nil {
		return nil, err
	}
	h.res.Organizations = append(h.res.Organizations, OrganizationPut{Name: name, Fields: f})
	return starlark.None, nil
}

// orgArg is an organization= argument: None leaves it, a name (or "" for the provider's) sets it.
func orgArg(name string, v starlark.Value) (*string, error) {
	switch o := v.(type) {
	case nil, starlark.NoneType:
		return nil, nil
	case starlark.String:
		s := string(o)
		return &s, nil
	default:
		return nil, fmt.Errorf("%s(): organization is a name, \"\" (the provider's own) or None, got %s", name, v.Type())
	}
}

func (h *host) rowValue(name string, read func() (*expr.Row, error)) (starlark.Value, error) {
	if h.env.Reader == nil {
		return nil, fmt.Errorf("%s() is not available here", name)
	}
	r, err := read()
	if err != nil {
		h.err = err
		return nil, err
	}
	if r == nil {
		return starlark.None, nil
	}
	return structOf(reflect.ValueOf(*r)), nil
}

// share(record, group, access="read"): share a record with a group (its id or name), to "read" or "work" on, or
// with access=None stop sharing it (docs/apps-platform.md §9.9). Applied after the run, like update() and comment();
// the runner must hold records:update for the record's type. Not in before rules: the record may not exist yet.
func (h *host) share(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var rec starlark.Value
	var group string
	var access starlark.Value = starlark.String("read")
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "record", &rec, "group", &group, "access?", &access); err != nil {
		return nil, err
	}
	how := ""
	switch a := access.(type) {
	case starlark.NoneType:
	case starlark.String:
		how = string(a)
		if how != "read" && how != "work" {
			return nil, fmt.Errorf("share(): access must be \"read\", \"work\" or None (stop sharing), got %q", how)
		}
	default:
		return nil, fmt.Errorf("share(): access must be \"read\", \"work\" or None, got %s", access.Type())
	}
	id, err := h.recordID(rec)
	if err != nil {
		return nil, err
	}
	switch {
	case h.own(id) && !h.env.Allow.Comments:
		return nil, fmt.Errorf("share() is not available here")
	case !h.own(id) && !h.env.Allow.Others:
		return nil, fmt.Errorf("share() can only share the record this runs for here")
	case strings.TrimSpace(group) == "":
		return nil, fmt.Errorf("share(): name the group, by its id or name")
	case h.effects() >= maxEffects:
		return nil, fmt.Errorf("a script may make at most %d changes", maxEffects)
	}
	h.res.Shares = append(h.res.Shares, Share{Record: id, Group: group, Access: how})
	return starlark.None, nil
}

// directory says whether directory data may be brought in here (workflow steps and async rules: where a script may
// change other records), and that the run has room for one more change.
func (h *host) directory(name string) error {
	switch {
	case !h.env.Allow.Others:
		return fmt.Errorf("%s() is not available here", name)
	case h.effects() >= maxEffects:
		return fmt.Errorf("a script may make at most %d changes", maxEffects)
	}
	return nil
}

// fieldsArg reads a dict of field values (None: none).
func fieldsArg(name string, v starlark.Value) (map[string]any, error) {
	if v == nil || v == starlark.None {
		return nil, nil
	}
	d, ok := v.(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("%s(): fields is a dict of field name to value, got %s", name, v.Type())
	}
	x, err := toGo(d)
	if err != nil {
		return nil, fmt.Errorf("%s(): fields: %w", name, err)
	}
	out, _ := x.(map[string]any)
	return out, nil
}

// put_row(table, name, fields={}): add a row of an app's table by its name, or bring the one of that name (any case)
// up to date. Needs data:write:<table>.
func (h *host) putRow(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var table, name string
	var fields starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "table", &table, "name", &name, "fields?", &fields); err != nil {
		return nil, err
	}
	if err := h.directory(b.Name()); err != nil {
		return nil, err
	}
	f, err := fieldsArg(b.Name(), fields)
	if err != nil {
		return nil, err
	}
	h.res.Rows = append(h.res.Rows, RowPut{Table: table, Name: name, Fields: f})
	return starlark.None, nil
}

// put_group(name, description=None, organization=None): add a group, or give the one of that name (any case) the
// description, and the organization of that name ("": the provider's). Needs groups:manage (and organizations:manage
// to move it).
func (h *host) putGroup(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var name string
	var desc starlark.Value = starlark.None
	var org starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "name", &name, "description?", &desc, "organization?", &org); err != nil {
		return nil, err
	}
	if err := h.directory(b.Name()); err != nil {
		return nil, err
	}
	o, err := orgArg(b.Name(), org)
	if err != nil {
		return nil, err
	}
	g := GroupPut{Name: name, Organization: o}
	if s, ok := desc.(starlark.String); ok {
		d := string(s)
		g.Description = &d
	}
	h.res.Groups = append(h.res.Groups, g)
	return starlark.None, nil
}

// put_person(email, name=None, active=None, role=None, fields={}, password=None): add a person by email, or bring the
// one with that address up to date. role "agent" raises an end user to agent (never lowers anyone, never touches an
// admin); active False deactivates, True reactivates; fields are the fields apps add to people; password is set only
// for someone it creates; organization puts them in the organization of that name ("": the provider's). Needs
// users:manage (and organizations:manage for organization).
func (h *host) putPerson(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var email string
	var name, role, password string
	var active, fields, org starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "email", &email, "name?", &name, "active?", &active,
		"role?", &role, "fields?", &fields, "password?", &password, "organization?", &org); err != nil {
		return nil, err
	}
	if err := h.directory(b.Name()); err != nil {
		return nil, err
	}
	if role != "" && role != "end_user" && role != "agent" {
		return nil, fmt.Errorf("put_person(): role is \"end_user\" or \"agent\", got %q", role)
	}
	f, err := fieldsArg(b.Name(), fields)
	if err != nil {
		return nil, err
	}
	o, err := orgArg(b.Name(), org)
	if err != nil {
		return nil, err
	}
	p := PersonPut{Email: email, Name: name, Role: role, Fields: f, Password: password, Organization: o}
	if bv, ok := active.(starlark.Bool); ok {
		a := bool(bv)
		p.Active = &a
	}
	h.res.People = append(h.res.People, p)
	return starlark.None, nil
}

// add_member(group, email): put a person (by email) in a group (by name). Needs groups:manage.
func (h *host) addMember(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var group, email string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "group", &group, "email", &email); err != nil {
		return nil, err
	}
	if err := h.directory(b.Name()); err != nil {
		return nil, err
	}
	h.res.Members = append(h.res.Members, MemberPut{Group: group, Person: email})
	return starlark.None, nil
}

// abort(message): stop, refusing the save (a before rule) or failing the step (a workflow).
func (h *host) abort(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var msg string
	if err := starlark.UnpackArgs(b.Name(), args, kwargs, "message", &msg); err != nil {
		return nil, err
	}
	if !h.env.Allow.Abort {
		return nil, fmt.Errorf("abort() is not available here")
	}
	return nil, &Abort{Message: msg}
}

// changeTime reads update()'s at=: when the change happened, as RFC 3339 text (2026-03-02T09:00:00Z). Empty text is
// no time. Whether the app may say so, and whether the time is allowed, is the save's to judge.
func changeTime(v starlark.Value) (*time.Time, error) {
	text, ok := starlark.AsString(v)
	if !ok {
		return nil, fmt.Errorf("at is a time in RFC 3339 text, such as \"2026-03-02T09:00:00Z\"")
	}
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(text))
	if err != nil {
		return nil, fmt.Errorf("at: %q is not a time in RFC 3339, such as \"2026-03-02T09:00:00Z\"", text)
	}
	return &t, nil
}
