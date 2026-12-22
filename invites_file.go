package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"gitlab.gutocarvalho.net/open/base/goweb/confkit"
)

// The invitations service's settings (decision 0011): the invites_service section of the
// platform's own centraliza.yaml, the file both processes mount. The service has no database,
// so there is no last good copy and no reload: it reads the file at start and refuses to start
// on one that does not load, naming the key, never the value. A change needs a restart.
//
// The environment holds only where it listens (CENTRALIZA_LISTEN), the file (CENTRALIZA_CONFIG)
// and its two secrets: the platform's token for it, from the variable the panel's
// invites.token_env names (default CENTRALIZA_INVITES_TOKEN, the same on both sides), and the
// central's machine token, CENTRALIZA_INVITES_CENTRAL_TOKEN.

type fileInvitesService struct {
	CentralURL   *string  `yaml:"central_url"`
	CentralHost  *string  `yaml:"central_host"`
	Project      *string  `yaml:"project"`
	PeopleOrg    *string  `yaml:"people_org"`
	AdminOrg     *string  `yaml:"admin_org"`
	LoginURL     *string  `yaml:"login_url"`
	GlobalAdmins []string `yaml:"global_admins"`
	Source       *string  `yaml:"source"`
	AppName      *string  `yaml:"app_name"`
	PerOrgHour   *int     `yaml:"per_org_hour"`
	TotalHour    *int     `yaml:"total_hour"`
}

// invitesKeys: each key of invites_service and the variable suffix that held it up to 0.14
// (VIGIA_ONE_<env>); either name set in the environment refuses the start (checkEnv).
var invitesKeys = []struct{ key, env string }{
	{"central_url", "INVITES_CENTRAL_URL"}, {"central_host", "INVITES_CENTRAL_HOST"}, {"project", "INVITES_PROJECT"},
	{"people_org", "INVITES_PEOPLE_ORG"}, {"admin_org", "INVITES_ADMIN_ORG"}, {"login_url", "INVITES_LOGIN_URL"},
	{"global_admins", "INVITES_GLOBAL_ADMINS"}, {"source", "INVITES_SOURCE"}, {"app_name", "INVITES_APP_NAME"},
	{"per_org_hour", "INVITES_PER_ORG_HOUR"}, {"total_hour", "INVITES_TOTAL_HOUR"},
}

// readConfigFile reads the settings file, bounded: it is small, and never a stream.
func readConfigFile(path string) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- the operator's CENTRALIZA_CONFIG
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil {
		return nil, err
	}
	if len(b) > 1<<20 {
		return nil, errors.New("larger than 1 MiB")
	}
	return b, nil
}

// loadInvitesConfig reads the service's settings from the file (data) and its secrets through
// getenv. The whole file is decoded strictly, as the panel decodes it, so a file one process
// takes the other takes too; only invites_service is checked further here.
func loadInvitesConfig(data []byte, getenv func(string) string) (invitesConfig, error) {
	var fc fileConfig
	if err := confkit.Decode(data, &fc); err != nil {
		return invitesConfig{}, err
	}
	f, err := parseConfigFile(data)
	if err != nil {
		return invitesConfig{}, err
	}
	s := fc.InvitesService
	if s == nil {
		return invitesConfig{}, errors.New("invites_service: missing; the invitations service's settings are this section (config.example.yaml)")
	}
	str := func(v *string, def string) string {
		if v == nil {
			return def
		}
		return strings.TrimSpace(*v)
	}
	tokenVar := "CENTRALIZA_INVITES_TOKEN"
	if n, ok := f.alias[tokenVar]; ok {
		tokenVar = n // invites.token_env: the same variable on both sides
	}
	c := invitesConfig{
		listen: strings.TrimSpace(getenv("CENTRALIZA_LISTEN")), token: strings.TrimSpace(getenv(tokenVar)),
		centralURL: str(s.CentralURL, ""), centralHost: str(s.CentralHost, ""),
		centralToken: strings.TrimSpace(getenv("CENTRALIZA_INVITES_CENTRAL_TOKEN")),
		project:      str(s.Project, ""), peopleOrg: str(s.PeopleOrg, ""), adminOrg: str(s.AdminOrg, ""),
		source: str(s.Source, "oidc"), loginURL: strings.TrimRight(str(s.LoginURL, ""), "/"), appName: str(s.AppName, "vigia"),
		perOrgHour: 20, totalHour: 100,
	}
	if c.listen == "" {
		c.listen = ":8080" // its own container: the same port and healthcheck as the platform's
	}
	var errs []string
	if len(c.token) < 32 {
		errs = append(errs, tokenVar+" must be 32+ random characters (the platform's token for the service)")
	}
	if c.centralToken == "" {
		errs = append(errs, "CENTRALIZA_INVITES_CENTRAL_TOKEN must be the machine user's token")
	}
	if !strings.HasPrefix(c.centralURL, "http://") && !strings.HasPrefix(c.centralURL, "https://") {
		errs = append(errs, "invites_service.central_url must be the central's API base, http(s)://...")
	}
	for k, v := range map[string]string{"project": c.project, "people_org": c.peopleOrg, "admin_org": c.adminOrg} {
		if !centralIDRE.MatchString(v) {
			errs = append(errs, "invites_service."+k+" must be an id at the central (digits)")
		}
	}
	if !strings.HasPrefix(c.loginURL, "https://") && !strings.HasPrefix(c.loginURL, "http://") {
		errs = append(errs, "invites_service.login_url must be the central's public URL, https://...")
	}
	if c.source == "" || c.appName == "" {
		errs = append(errs, "invites_service.source and app_name: leave the key out instead of empty")
	}
	for i, g := range s.GlobalAdmins {
		if !centralIDRE.MatchString(strings.TrimSpace(g)) {
			errs = append(errs, fmt.Sprintf("invites_service.global_admins entry %d: a central user id (digits)", i+1))
			break
		}
		c.globals = append(c.globals, strings.TrimSpace(g))
	}
	for _, n := range []struct {
		key string
		v   *int
		out *int
	}{{"per_org_hour", s.PerOrgHour, &c.perOrgHour}, {"total_hour", s.TotalHour, &c.totalHour}} {
		if n.v == nil {
			continue
		}
		if *n.v < 1 {
			errs = append(errs, "invites_service."+n.key+" must be a positive number")
			continue
		}
		*n.out = *n.v
	}
	if len(errs) > 0 {
		return c, errors.New(strings.Join(errs, "; "))
	}
	return c, nil
}
