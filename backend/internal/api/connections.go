package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/secrets"
)

// What apps' workflows may reach outside ServiceLater (docs/apps-platform.md §7): the hosts their manifests allow
// (http: permissions, approved at install) and the secrets they declare (config, type secret), whose values an admin
// sets here. A value is never shown again.

type connectionSecretDTO struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Set says a value is stored (encrypted); UpdatedAt and UpdatedBy when, and by whom.
	Set       bool       `json:"set"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	UpdatedBy string     `json:"updated_by,omitempty"`
}

// connectionSettingDTO is a setting an app declares that is not a secret: its workflows and scripts read it as
// config.<key>.
type connectionSettingDTO struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Type is string, bool or int.
	Type string `json:"type" enum:"string,bool,int"`
	// Value is what is set here, absent when nothing is; Default what is read then.
	Value     any        `json:"value,omitempty"`
	Default   any        `json:"default,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	UpdatedBy string     `json:"updated_by,omitempty"`
}

type connectionDTO struct {
	App string `json:"app"`
	// Hosts are the hosts its http.request steps may call (*.example.com: its subdomains).
	Hosts    []string               `json:"hosts"`
	Secrets  []connectionSecretDTO  `json:"secrets"`
	Settings []connectionSettingDTO `json:"settings"`
}

// manifests reads the installed apps' manifests, as the system (apps are not the app role's to read).
func (h *handlers) manifests(r *http.Request) (map[string]apps.Manifest, error) {
	out := map[string]apps.Manifest{}
	err := db.WithSystem(r.Context(), h.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		for _, a := range h.apps.Apps() {
			row, err := q.GetApp(r.Context(), a.Name)
			if err != nil {
				return err
			}
			var m apps.Manifest
			if err := json.Unmarshal(row.Manifest, &m); err != nil {
				return err
			}
			out[a.Name] = m
		}
		return nil
	})
	return out, err
}

// GET /connections (settings:manage): each installed app that calls out, with the hosts it may call and the secrets
// it declares (whether each is set, never its value).
func (h *handlers) listConnections(w http.ResponseWriter, r *http.Request) {
	ms, err := h.manifests(r)
	if err != nil {
		writeDBError(w, err)
		return
	}
	out := []connectionDTO{}
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		status, err := q.SecretStatus(r.Context())
		if err != nil {
			return err
		}
		stored, err := q.ListAppConfig(r.Context())
		if err != nil {
			return err
		}
		for _, a := range h.apps.Apps() {
			m := ms[a.Name]
			c := connectionDTO{App: a.Name, Hosts: apps.HTTPHosts(m.Permissions), Secrets: []connectionSecretDTO{}, Settings: []connectionSettingDTO{}}
			for _, item := range m.Config {
				if item.Secret() {
					continue
				}
				st := connectionSettingDTO{Key: item.Key, Label: item.Label, Type: item.Type, Default: item.Default}
				for _, row := range stored {
					if row.AppName == a.Name && row.Key == item.Key {
						var v any
						if json.Unmarshal(row.Value, &v) == nil {
							st.Value = v
						}
						st.UpdatedAt, st.UpdatedBy = &row.UpdatedAt.Time, row.UpdatedByName
					}
				}
				c.Settings = append(c.Settings, st)
			}
			if c.Hosts == nil {
				c.Hosts = []string{}
			}
			for _, item := range m.Config {
				if item.Type != "secret" {
					continue
				}
				s := connectionSecretDTO{Key: item.Key, Label: item.Label}
				name := apps.AppSecretName(a.Name, item.Key)
				for _, st := range status {
					if st.Name == name {
						s.Set, s.UpdatedAt, s.UpdatedBy = true, &st.UpdatedAt.Time, st.UpdatedByName
					}
				}
				c.Secrets = append(c.Secrets, s)
			}
			if len(c.Hosts) > 0 || len(c.Secrets) > 0 || len(c.Settings) > 0 {
				out = append(out, c)
			}
		}
		return nil
	}) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "key_configured": h.keys.Configured()})
}

// connectionSecretRequest is a secret's new value; null clears it.
type connectionSecretRequest struct {
	Value nullable[string] `json:"value"`
}

// PUT /connections/{app}/secrets/{key} (settings:manage) with {"value"}: set (or, with null, clear) a secret the app
// declares, which its http.request steps send. It is kept encrypted and never shown again.
func (h *handlers) putConnectionSecret(w http.ResponseWriter, r *http.Request) {
	app, key := chi.URLParam(r, "app"), chi.URLParam(r, "key")
	var req connectionSecretRequest
	if !decode(w, r, &req) {
		return
	}
	ms, err := h.manifests(r)
	if err != nil {
		writeDBError(w, err)
		return
	}
	m, installed := ms[app]
	if !installed || !slices.ContainsFunc(m.Config, func(c apps.ConfigItem) bool { return c.Key == key && c.Type == "secret" }) {
		writeError(w, http.StatusNotFound, "the app declares no such secret")
		return
	}
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		name := apps.AppSecretName(app, key)
		if !req.Value.Set || req.Value.Value == nil || *req.Value.Value == "" {
			return secrets.Clear(r.Context(), q, name)
		}
		if !h.keys.Configured() {
			return invalid("the server has no secrets key, so it cannot store the secret: set SL_SECRETS_KEY or SL_SECRETS_KEY_FILE and restart")
		}
		return secrets.Set(r.Context(), q, h.keys, name, *req.Value.Value)
	}) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// connectionSettingRequest is a setting's new value (text, true or false, or a whole number, as the setting says);
// null clears it, so its default is read again.
type connectionSettingRequest struct {
	Value nullable[any] `json:"value"`
}

// PUT /connections/{app}/settings/{key} (settings:manage) with {"value"}: set (or, with null, clear) a setting the
// app declares that is not a secret. Its workflows and their scripts read it as config.<key> from their next step.
func (h *handlers) putConnectionSetting(w http.ResponseWriter, r *http.Request) {
	app, key := chi.URLParam(r, "app"), chi.URLParam(r, "key")
	var req connectionSettingRequest
	if !decode(w, r, &req) {
		return
	}
	ms, err := h.manifests(r)
	if err != nil {
		writeDBError(w, err)
		return
	}
	m, installed := ms[app]
	i := slices.IndexFunc(m.Config, func(c apps.ConfigItem) bool { return c.Key == key && !c.Secret() })
	if !installed || i < 0 {
		writeError(w, http.StatusNotFound, "the app declares no such setting")
		return
	}
	var value []byte
	if req.Value.Set && req.Value.Value != nil {
		v, err := m.Config[i].Check(*req.Value.Value)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		if value, err = json.Marshal(v); err != nil {
			writeDBError(w, err)
			return
		}
	}
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		if value == nil {
			if err := q.ClearAppConfig(r.Context(), dbgen.ClearAppConfigParams{AppName: app, Key: key}); err != nil {
				return err
			}
		} else if err := q.SetAppConfig(r.Context(), dbgen.SetAppConfigParams{AppName: app, Key: key, Value: value}); err != nil {
			return err
		}
		// Every server's registry reloads, as after an install, so workflows read it from their next step.
		return q.NotifyAppChanges(r.Context(), app)
	}) {
		return
	}
	if err := h.apps.Load(r.Context()); err != nil {
		writeDBError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
