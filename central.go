package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// central talks to the central sign-in's API (Zitadel) with the invitations service's own
// machine token. Only the invitations service holds one (decision 0003).
type central struct {
	base    string // e.g. http://central-api:8080, no trailing slash
	host    string // Host header when base is an internal address ("" = base's host)
	token   string
	project string // the project vigia
	client  *http.Client
}

func newCentral(base, host, token, project string) *central {
	return &central{base: strings.TrimRight(base, "/"), host: host, token: token, project: project,
		client: &http.Client{
			Timeout: 10 * time.Second,
			// the token goes only where it was configured: never follow a redirect
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}}
}

// centralError is an answer of the central that is not 2xx. Its body is logged, never shown.
type centralError struct {
	Status int
	Body   string
}

func (e *centralError) Error() string { return fmt.Sprintf("central: %d %s", e.Status, e.Body) }

func isStatus(err error, status int) bool {
	var ce *centralError
	return errors.As(err, &ce) && ce.Status == status
}

func (c *central) call(ctx context.Context, method, path, org string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	// #nosec G704 -- base from CENTRALIZA_INVITES_CENTRAL_URL, ids PathEscape'd, no redirects
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if c.host != "" { // an internal address: the central answers as its public name, over https
		req.Host = c.host
		req.Header.Set("X-Forwarded-Proto", "https")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if org != "" {
		req.Header.Set("x-zitadel-orgid", org)
	}
	res, err := c.client.Do(req) // #nosec G704 -- base from CENTRALIZA_INVITES_CENTRAL_URL, ids PathEscape'd, no redirects
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) { // the URL is ours, but keep the error short
			return fmt.Errorf("central: %s %s: %v", method, path, ue.Err)
		}
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		msg := string(data)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return &centralError{Status: res.StatusCode, Body: msg}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// person is an account at the central, as the invitations service sees it.
type person struct {
	ID       string
	Org      string // the organization the account lives in
	Name     string
	Email    string
	Verified bool // the e-mail was confirmed (accepting the invitation does it)
	Password bool // a password was ever set
}

type v2User struct {
	UserID  string `json:"userId"`
	Details struct {
		ResourceOwner string `json:"resourceOwner"`
	} `json:"details"`
	Username string `json:"username"`
	Human    *struct {
		Profile struct {
			DisplayName string `json:"displayName"`
		} `json:"profile"`
		Email struct {
			Email      string `json:"email"`
			IsVerified bool   `json:"isVerified"`
		} `json:"email"`
		PasswordChanged string `json:"passwordChanged"`
	} `json:"human"`
}

func (u v2User) person() person {
	p := person{ID: u.UserID, Org: u.Details.ResourceOwner, Name: u.Username}
	if u.Human != nil {
		p.Email, p.Verified = u.Human.Email.Email, u.Human.Email.IsVerified
		p.Password = u.Human.PasswordChanged != ""
		if u.Human.Profile.DisplayName != "" {
			p.Name = u.Human.Profile.DisplayName
		}
	}
	return p
}

// byEmail lists the human accounts with exactly this e-mail (case ignored), in any organization.
func (c *central) byEmail(ctx context.Context, email string) ([]person, error) {
	var out struct {
		Result []v2User `json:"result"`
	}
	q := map[string]any{"queries": []any{
		map[string]any{"emailQuery": map[string]any{"emailAddress": email, "method": "TEXT_QUERY_METHOD_EQUALS_IGNORE_CASE"}},
		map[string]any{"typeQuery": map[string]any{"type": "TYPE_HUMAN"}},
	}, "query": map[string]any{"limit": 10}}
	if err := c.call(ctx, "POST", "/v2/users", "", q, &out); err != nil {
		return nil, err
	}
	ps := make([]person, 0, len(out.Result))
	for _, u := range out.Result {
		ps = append(ps, u.person())
	}
	return ps, nil
}

func (c *central) user(ctx context.Context, id string) (person, error) {
	var out struct {
		User v2User `json:"user"`
	}
	if err := c.call(ctx, "GET", "/v2/users/"+url.PathEscape(id), "", nil, &out); err != nil {
		return person{}, err
	}
	return out.User.person(), nil
}

// createPerson makes a human account in org, with the e-mail not yet confirmed.
func (c *central) createPerson(ctx context.Context, org, email string) (string, error) {
	local, _, _ := strings.Cut(email, "@")
	in := map[string]any{
		"organization": map[string]any{"orgId": org},
		"username":     email,
		"profile":      map[string]any{"givenName": local, "familyName": "-", "displayName": local},
		"email":        map[string]any{"email": email, "isVerified": false},
	}
	var out struct {
		UserID string `json:"userId"`
	}
	if err := c.call(ctx, "POST", "/v2/users/human", "", in, &out); err != nil {
		return "", err
	}
	return out.UserID, nil
}

// invite sends the invitation e-mail: a link to the login's own page that sets the password.
func (c *central) invite(ctx context.Context, userID, urlTemplate, appName string) error {
	in := map[string]any{"sendCode": map[string]any{"urlTemplate": urlTemplate, "applicationName": appName}}
	return c.call(ctx, "POST", "/v2/users/"+url.PathEscape(userID)+"/invite_code", "", in, nil)
}

// projectGrant is the id of the grant of the project vigia to org ("" when it has none) and
// the organization's name, for the invitation's subject.
func (c *central) projectGrant(ctx context.Context, org string) (string, string, error) {
	var out struct {
		Result []struct {
			GrantID        string `json:"grantId"`
			GrantedOrgID   string `json:"grantedOrgId"`
			GrantedOrgName string `json:"grantedOrgName"`
			State          string `json:"state"`
		} `json:"result"`
	}
	q := map[string]any{"query": map[string]any{"limit": 1000}}
	if err := c.call(ctx, "POST", "/management/v1/projects/"+url.PathEscape(c.project)+"/grants/_search", "", q, &out); err != nil {
		return "", "", err
	}
	for _, g := range out.Result {
		if g.GrantedOrgID == org && g.State != "PROJECT_GRANT_STATE_INACTIVE" {
			return g.GrantID, g.GrantedOrgName, nil
		}
	}
	return "", "", nil
}

// grant is one person's roles of the project vigia in one organization.
type grant struct {
	ID     string   `json:"id"`
	UserID string   `json:"userId"`
	Name   string   `json:"displayName"`
	Login  string   `json:"preferredLoginName"`
	Email  string   `json:"email"`
	Roles  []string `json:"roleKeys"`
	// no "orgId" here: on a grant it is the organization that gives the role, not the
	// account's own (measured); the account's organization comes from user()
	PGrant  string  `json:"projectGrantId"`
	Details details `json:"details"`
}

// grants lists the roles of the project vigia that org gave (its project grant pgrant).
func (c *central) grants(ctx context.Context, org, pgrant string) ([]grant, error) {
	var out struct {
		Result []grant `json:"result"`
	}
	q := map[string]any{"query": map[string]any{"limit": 1000}, "queries": []any{
		map[string]any{"projectIdQuery": map[string]any{"projectId": c.project}},
		map[string]any{"projectGrantIdQuery": map[string]any{"projectGrantId": pgrant}},
	}}
	if err := c.call(ctx, "POST", "/management/v1/users/grants/_search", org, q, &out); err != nil {
		return nil, err
	}
	gs := out.Result[:0]
	for _, g := range out.Result { // the query already filters; keep only what it promised
		if g.PGrant == pgrant {
			gs = append(gs, g)
		}
	}
	return gs, nil
}

func (c *central) addGrant(ctx context.Context, org, pgrant, userID, role string) error {
	in := map[string]any{"projectId": c.project, "projectGrantId": pgrant, "roleKeys": []string{role}}
	return c.call(ctx, "POST", "/management/v1/users/"+url.PathEscape(userID)+"/grants", org, in, nil)
}

// setGrant changes a grant's role and returns the grant's sequence after the write (0 when
// the central did not say): a search that shows the grant at that sequence or later has it.
func (c *central) setGrant(ctx context.Context, org, userID, grantID, role string) (uint64, error) {
	in := map[string]any{"roleKeys": []string{role}}
	var out struct {
		Details details `json:"details"`
	}
	err := c.call(ctx, "PUT", "/management/v1/users/"+url.PathEscape(userID)+"/grants/"+url.PathEscape(grantID), org, in, &out)
	return out.Details.seq(), err
}

// details is the central's change record of an object; its sequence grows with every change
// of that object.
type details struct {
	Sequence string `json:"sequence"`
}

func (d details) seq() uint64 {
	n, _ := strconv.ParseUint(d.Sequence, 10, 64)
	return n
}

func (c *central) removeGrant(ctx context.Context, org, userID, grantID string) error {
	return c.call(ctx, "DELETE", "/management/v1/users/"+url.PathEscape(userID)+"/grants/"+url.PathEscape(grantID), org, nil, nil)
}
