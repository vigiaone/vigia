package main

import (
	"net/http"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

// The connections page (decision 0015): read only. For the organization the page is for it shows
// the apps a person reaches with the same central sign-in and the role each gives, and the role
// map that is one and the same across them (owner, admin, editor, viewer). It changes nothing: who
// belongs and with which role is set at the central (Zitadel), and the people page (admins only)
// is where a membership is managed. There is no privileged call here.

// connApp is one application an organization reaches through the central sign-in.
type connApp struct {
	Name, Desc, URL string
	External        bool // its own address, opened in a new tab (vs a page of this platform)
	Connected       bool // the organization has it (Sonda is connected only when centraliza.yaml's sonda names it)
}

// roleRow is one role in the map, marked when it is the viewer's own in this organization.
type roleRow struct {
	Role    string // owner | admin | editor | viewer
	Current bool
}

// connectionsView is the connections page's data.
type connectionsView struct {
	Apps  []connApp
	Roles []roleRow
	Role  auth.OrgRole // the viewer's role here ("" for a global administrator)
}

// handleConnections renders the connections page for the organization in the request.
func (s *server) handleConnections(w http.ResponseWriter, r *http.Request) {
	p, ok := s.orgPage(w, r)
	if !ok {
		return
	}
	apps := []connApp{{Name: "Vigia", Desc: p.T["conn_vigia"], URL: p.Org.URL("/"), Connected: true}}
	sonda := connApp{Name: "Sonda", Desc: p.T["conn_sonda"], External: true}
	if u := p.Sondas[p.Org.Slug]; webLink(u) {
		sonda.URL, sonda.Connected = u, true
	}
	apps = append(apps, sonda)

	p.Connections = &connectionsView{Apps: apps, Roles: roleRows(p.Role), Role: p.Role}
	s.render(w, http.StatusOK, "connections.html", p)
}

// roleRows is the role map, in rank order, with the viewer's own role marked. A global
// administrator (an empty role) marks none: they are above the organization's roles, not one of them.
func roleRows(current auth.OrgRole) []roleRow {
	order := []auth.OrgRole{auth.OrgOwner, auth.OrgAdmin, auth.OrgEditor, auth.OrgViewer}
	rows := make([]roleRow, 0, len(order))
	for _, role := range order {
		rows = append(rows, roleRow{Role: string(role), Current: role == current})
	}
	return rows
}
