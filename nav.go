package main

import (
	"errors"
	"strings"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

// The two lines at the top of every page of an organization: above, its overview, its people and
// how to work on it with an agent;
// below, one link per module, in the platform's order. The links say the modules' names, not what
// each page is about (the page's own title does): they are short, so all of them fit on one line.
var modules = []navLink{
	{Path: "/monitora", Name: "Monitora"},
	{Path: "/rastreia", Name: "Rastreia"},
	{Path: "/atualiza", Name: "Atualiza"},
	{Path: "/registra", Name: "Registra"},
	{Path: "/fareja", Name: "Fareja"},
	{Path: "/inspeciona", Name: "Inspeciona"},
	{Path: "/valida", Name: "Valida"},
	{Path: "/atende", Name: "Atende"},
}

type navLink struct {
	Path, Name string
	Current    bool
}

// parseSonda reads "organization=address" entries with commas between them (centraliza.yaml's sonda, decision 0014).
func parseSonda(list string) (map[string]string, error) {
	out := map[string]string{}
	for _, e := range strings.Split(list, ",") {
		if e = strings.TrimSpace(e); e == "" {
			continue
		}
		org, u, _ := strings.Cut(e, "=")
		if _, twice := out[org]; org == "" || twice || !webLink(u) || checkPanelURL(u) != nil {
			return nil, errors.New("each entry is organization=https://address, one for each organization")
		}
		out[org] = u
	}
	return out, nil
}

// Modules are the bar's module links, the page's own marked.
func (p page) Modules() []navLink {
	out := make([]navLink, len(modules))
	for i, m := range modules {
		out[i] = navLink{Path: p.Org.URL(m.Path), Name: m.Name, Current: p.Path == p.Org.URL(m.Path)}
	}
	return out
}

// CanPeople: the people page exists and this person may open it (the route asks for the same:
// an admin or owner of the organization, or a global administrator, who has no role in it).
func (p page) CanPeople() bool {
	return p.Invites && p.Org.ProviderID != "" && (p.Role == auth.OrgOwner || p.Role == auth.OrgAdmin || p.Role == "")
}

// The repository that prepares an agent, and its guide in the page's language.
const agentRepo = "https://gitlab.gutocarvalho.net/open/vigia/agente"

func (p page) AgentRepo() string { return agentRepo }

func (p page) AgentGuide() string {
	if p.Lang == "pt" {
		return agentRepo + "/-/blob/main/docs/guide.pt.md"
	}
	return agentRepo + "/-/blob/main/docs/guide.md"
}

// Manages: who hears that a module has a new version, those who can do something about it.
func (p page) Manages() bool {
	return p.Org.Slug != "" && (p.Role == "" || p.Role.Level() >= auth.Admin)
}
