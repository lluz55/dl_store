package server

import (
	"log"
	"net/http"

	"github.com/lluz55/dl_store/internal/registry"
)

// Runtime identities, for publishers (the MCP). Users added here never get
// publishing rights: that stays with Nix or the host CLI, so an agent cannot
// grant itself or others more power. dl_conn's allowlist is updated on the
// host by dl-store-authorize, which watches the overlay file.

func (s *Server) identities(w http.ResponseWriter) bool {
	if s.Identities == nil {
		writeErr(w, http.StatusNotImplemented, "runtime users are disabled on this server")
		return false
	}
	return true
}

func (s *Server) handleAddUser(w http.ResponseWriter, r *http.Request) {
	if !s.identities(w) {
		return
	}
	var body struct {
		Name string `json:"name"`
		Npub string `json:"npub"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var u registry.User
	reg, err := s.Identities.Edit(func(o *registry.Overlay, d registry.Declared) error {
		var err error
		u, err = o.AddUser(d, body.Name, body.Npub, false)
		return err
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	log.Printf("users: %s added %s (%s)", userFrom(r).Name, u.Name, u.Npub)
	writeJSON(w, http.StatusCreated, map[string]any{"user": u, "audience": reg.Describe()})
}

func (s *Server) handleRemoveUser(w http.ResponseWriter, r *http.Request) {
	if !s.identities(w) {
		return
	}
	name := r.PathValue("name")
	reg, err := s.Identities.Edit(func(o *registry.Overlay, d registry.Declared) error {
		return o.RemoveUser(d, name)
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	log.Printf("users: %s removed %s", userFrom(r).Name, name)
	writeJSON(w, http.StatusOK, reg.Describe())
}

func (s *Server) handleSetGroup(w http.ResponseWriter, r *http.Request) {
	if !s.identities(w) {
		return
	}
	var body struct {
		Members []string `json:"members"`
		Replace bool     `json:"replace"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	group := r.PathValue("name")
	reg, err := s.Identities.Edit(func(o *registry.Overlay, d registry.Declared) error {
		return o.SetGroup(d, group, body.Members, body.Replace)
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	log.Printf("groups: %s set %s %v (replace=%v)", userFrom(r).Name, group, body.Members, body.Replace)
	writeJSON(w, http.StatusOK, reg.Describe())
}

func (s *Server) handleRemoveGroup(w http.ResponseWriter, r *http.Request) {
	if !s.identities(w) {
		return
	}
	group := r.PathValue("name")
	reg, err := s.Identities.Edit(func(o *registry.Overlay, _ registry.Declared) error {
		return o.RemoveGroup(group)
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	log.Printf("groups: %s removed %s", userFrom(r).Name, group)
	writeJSON(w, http.StatusOK, reg.Describe())
}
