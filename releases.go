package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The latest version of each module and of the platform itself (decision 0013), looked up once a
// day in the two public places a release leaves: the repository's VERSION file and the image's
// tags. The latest is the highest tag that is not past VERSION: a tag alone would offer a version
// that was taken back, VERSION alone one whose image is still being built. Nothing about this
// installation goes out; updates.check: false turns it off.

const (
	releasesEvery = 24 * time.Hour
	releasesRetry = time.Hour // after a round in which something failed
	releasesBody  = 1 << 20   // bytes read of one answer
	releasesPages = 20        // pages of tags followed
)

// semver is X.Y.Z and the build after the dash.
type semver struct{ major, minor, patch, build int }

var semverRE = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:-(\d{1,9}))?$`)

// parseVersion reads X.Y.Z or X.Y.Z-BUILD; anything else (X.Y.Z-dev, latest) is not a release.
func parseVersion(s string) (semver, bool) {
	m := semverRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return semver{}, false
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v } // digits only, bounded above
	return semver{n(1), n(2), n(3), n(4)}, true
}

// compare orders by X.Y.Z, the build left out.
func (a semver) compare(b semver) int {
	return cmp.Or(cmp.Compare(a.major, b.major), cmp.Compare(a.minor, b.minor), cmp.Compare(a.patch, b.patch))
}

func (a semver) String() string {
	return fmt.Sprintf("%d.%d.%d-%d", a.major, a.minor, a.patch, a.build)
}

// latestOf is the highest X.Y.Z-BUILD among tags that is not past declared.
func latestOf(declared string, tags []string) (string, error) {
	top, ok := parseVersion(declared)
	if !ok {
		return "", errors.New("VERSION is not X.Y.Z")
	}
	var best semver
	found := false
	for _, t := range tags {
		v, ok := parseVersion(t)
		if !ok || !strings.Contains(t, "-") || v.compare(top) > 0 {
			continue
		}
		if !found || cmp.Or(v.compare(best), cmp.Compare(v.build, best.build)) > 0 {
			best, found = v, true
		}
	}
	if !found {
		return "", errors.New("no released image")
	}
	return best.String(), nil
}

// isNewer: latest is a later X.Y.Z than running. Another build of the same version is not an
// update, and a running version that isn't a release is not compared.
func isNewer(running, latest string) bool {
	r, ok1 := parseVersion(running)
	l, ok2 := parseVersion(latest)
	return ok1 && ok2 && l.compare(r) > 0
}

type releaseCheck struct {
	forge, registry string // base URLs; tests point them at a local server
	client          *http.Client

	mu     sync.RWMutex
	latest map[string]string // component → X.Y.Z-BUILD
}

func newReleaseCheck() *releaseCheck {
	return &releaseCheck{forge: "https://gitlab.gutocarvalho.net", registry: "https://registry.gutocarvalho.net",
		client: &http.Client{Timeout: 20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// of is the latest known version of a component; "" before the first lookup, or with it off.
func (r *releaseCheck) of(component string) string {
	if r == nil {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.latest[component]
}

// run looks everything up now and once a day, until ctx ends.
func (r *releaseCheck) run(ctx context.Context) {
	for {
		wait := releasesEvery
		if err := r.lookup(ctx); err != nil && ctx.Err() == nil {
			log.Printf("releases: %v", err)
			wait = releasesRetry
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// lookup asks for every component; one that fails keeps what was known of it.
func (r *releaseCheck) lookup(ctx context.Context) error {
	names := []string{"centraliza"}
	for c := range components {
		names = append(names, c)
	}
	slices.Sort(names)
	var errs []error
	for _, c := range names {
		v, err := r.fetch(ctx, c)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c, err))
			continue
		}
		r.mu.Lock()
		if r.latest == nil {
			r.latest = map[string]string{}
		}
		r.latest[c] = v
		r.mu.Unlock()
	}
	log.Printf("releases: latest versions of %d of %d apps read", len(names)-len(errs), len(names))
	return errors.Join(errs...)
}

func (r *releaseCheck) fetch(ctx context.Context, component string) (string, error) {
	declared, _, err := r.get(ctx, r.forge+"/open/vigia/"+component+"/-/raw/main/VERSION", "")
	if err != nil {
		return "", fmt.Errorf("VERSION: %w", err)
	}
	tags, err := r.tags(ctx, "images/"+component)
	if err != nil {
		return "", fmt.Errorf("tags: %w", err)
	}
	return latestOf(string(declared), tags)
}

// tags lists a public image's tags: an anonymous token from the forge, then the registry's pages.
func (r *releaseCheck) tags(ctx context.Context, image string) ([]string, error) {
	body, _, err := r.get(ctx, r.forge+"/jwt/auth?"+url.Values{"service": {"container_registry"}, "scope": {"repository:" + image + ":pull"}}.Encode(), "")
	if err != nil {
		return nil, err
	}
	var tok struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(body, &tok) != nil || tok.Token == "" {
		return nil, errors.New("no token")
	}
	var out []string
	last := ""
	for range releasesPages {
		q := url.Values{"n": {"1000"}}
		if last != "" {
			q.Set("last", last)
		}
		body, more, err := r.get(ctx, r.registry+"/v2/"+image+"/tags/list?"+q.Encode(), tok.Token)
		if err != nil {
			return nil, err
		}
		var l struct {
			Tags []string `json:"tags"`
		}
		if err := json.Unmarshal(body, &l); err != nil {
			return nil, errors.New("not a list of tags")
		}
		out = append(out, l.Tags...)
		if !more || len(l.Tags) == 0 {
			return out, nil
		}
		last = l.Tags[len(l.Tags)-1]
	}
	return nil, errors.New("too many pages")
}

// get reads one answer; more: the registry says there is another page. The next page's address
// is built here, never taken from the answer. Errors name the status, not the address.
func (r *releaseCheck) get(ctx context.Context, addr, token string) (body []byte, more bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, false, errors.New("bad address")
	}
	req.Header.Set("User-Agent", "vigia")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := r.client.Do(req)
	if err != nil {
		return nil, false, errors.New("no answer")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("status %d", res.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(res.Body, releasesBody+1))
	if err != nil {
		return nil, false, errors.New("answer cut short")
	}
	if len(body) > releasesBody {
		return nil, false, errors.New("answer too large")
	}
	return body, res.Header.Get("Link") != "", nil
}
