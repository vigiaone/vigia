// vigia-one is the central platform of the vigia family: the apps a client runs in its own
// network (registra first; rastreia, atualiza and the vigia monitor next) report what they
// collect here, only outbound (goweb/report), and each organization sees its own data in one
// place. See README.md.
package main

import (
	"cmp"
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"gitlab.gutocarvalho.net/open/base/goweb/apidocs"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gitlab.gutocarvalho.net/open/base/goweb/auth"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed assets
var assetFS embed.FS

// config holds every setting. They come from VIGIA_ONE_* environment variables (see
// vigia.env.example) and, with VIGIA_ONE_CONFIG, from vigia.yaml in front of them
// (config_file.go, decision 0009).
type config struct {
	listen  string // address to listen on, host:port; ":8080" listens on every address
	lang    string // language when the browser asks for neither pt nor en
	family  string // bolha (yellow) or gcn (red): the look, see VISUAL.md
	dataDir string // local accounts (VIGIA_ONE_AUTH=local), and the SQLite file when db is not set
	db      string // a postgres:// DSN, or a SQLite file path (default <dataDir>/vigia-one.db)
	auth    auth.Config
	// the invitations service (decision 0003); both empty = no people page
	invitesURL, invitesToken string
	central                  string // the central sign-in's name on the pages (the issuer's host)
	// whose X-Forwarded-For to believe (VIGIA_ONE_TRUSTED_PROXIES): the API's failure limit
	// counts per real address, not per proxy
	proxies []netip.Prefix
}

// apiTokens is the read API's token file (decision 0004), next to the app's data: tokens are
// "vigia-one_<id>_<secret>" (monitora's are "vigia_...": its old name), made with
// "vigia-one token add".
func (c config) apiTokens() *auth.Tokens {
	return &auth.Tokens{Path: filepath.Join(c.dataDir, "tokens.json"), Prefix: "vigia-one", TrustedProxies: c.proxies}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// loadConfig reads the settings from the environment alone (no VIGIA_ONE_CONFIG: 0.12 and
// earlier). withAuth: the web server needs sign-in; the commands don't.
func loadConfig(withAuth bool) (config, error) { return loadConfigFrom(os.Getenv, withAuth) }

// loadConfigFrom reads and checks every setting through get: the environment, or vigia.yaml's
// values in front of it (fileSettings.over). Nothing below reads the environment directly.
func loadConfigFrom(get func(string) string, withAuth bool) (config, error) {
	env := func(key, fallback string) string {
		if v := get(key); v != "" {
			return v
		}
		return fallback
	}
	c := config{
		listen:  env("VIGIA_ONE_LISTEN", ":8080"),
		lang:    env("VIGIA_ONE_LANG", "en"),
		family:  env("VIGIA_ONE_FAMILY", "gcn"),
		dataDir: env("VIGIA_ONE_DATA_DIR", "data"),
		central: centralName(get("VIGIA_ONE_OIDC_ISSUER")),
	}
	c.db = env("VIGIA_ONE_DB", filepath.Join(c.dataDir, "vigia-one.db"))
	if c.family != "bolha" && c.family != "gcn" {
		return c, fmt.Errorf("VIGIA_ONE_FAMILY must be bolha or gcn, got %q", c.family)
	}
	if _, _, err := net.SplitHostPort(c.listen); err != nil {
		return c, fmt.Errorf("VIGIA_ONE_LISTEN must be host:port or :port, got %q", c.listen)
	}
	if _, ok := translations[c.lang]; !ok {
		return c, fmt.Errorf("VIGIA_ONE_LANG must be pt or en, got %q", c.lang)
	}
	p, err := auth.ParseProxies(get("VIGIA_ONE_TRUSTED_PROXIES"))
	if err != nil {
		return c, fmt.Errorf("VIGIA_ONE_TRUSTED_PROXIES: %w", err)
	}
	c.proxies = p
	c.invitesURL, c.invitesToken = get("VIGIA_ONE_INVITES_URL"), get("VIGIA_ONE_INVITES_TOKEN")
	if c.invitesURL != "" && (!strings.HasPrefix(c.invitesURL, "http://") && !strings.HasPrefix(c.invitesURL, "https://") || len(c.invitesToken) < 32) {
		return c, fmt.Errorf("VIGIA_ONE_INVITES_URL must be the invitations service's http(s) URL, with VIGIA_ONE_INVITES_TOKEN (32+ characters)")
	}
	if withAuth {
		var err error
		if c.auth, err = authConfig(get, c.dataDir); err != nil {
			return c, err
		}
	}
	return c, nil
}

// authConfig is the sign-in from VIGIA_ONE_* (and VIGIA_ONE_AUTH_CONFIG, when set), read
// through getenv (the environment, or vigia.yaml in front of it): the server's and the user
// command's, so both see the same local provider, its id and its file.
func authConfig(getenv func(string) string, dataDir string) (auth.Config, error) {
	ac, err := auth.FromEnv("VIGIA_ONE", getenv, dataDir)
	if err != nil {
		return ac, err
	}
	ac.App = "vigia-one" // cookie and token names: the prefix lowercased has an underscore
	return ac, nil
}

// localProvider is ac's local accounts provider, if it has one.
func localProvider(ac auth.Config) (*auth.Local, bool) {
	ps := ac.Providers
	if len(ps) == 0 && ac.Provider != nil {
		ps = []auth.Provider{ac.Provider}
	}
	for _, p := range ps {
		if l, ok := p.(*auth.Local); ok {
			return l, true
		}
	}
	return nil, false
}

// localID is the id the local provider signs its accounts in with (User.Source and the
// owner of their tokens): the one it is given, or goweb's default, its kind.
func localID(l *auth.Local) string { return cmp.Or(l.ID, "local") }

// healthURL is where the container healthcheck finds the server. It follows
// VIGIA_ONE_LISTEN: a wildcard or empty host means "this machine".
func healthURL(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", err
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}

func healthcheck() int {
	u, err := healthURL(env("VIGIA_ONE_LISTEN", ":8080"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(u) // #nosec G107 -- local health probe, URL built from our own listen address
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

const usage = `vigia-one: the central platform the family's apps report to.

  vigia-one                         serve (settings: VIGIA_ONE_CONFIG's vigia.yaml, see
                                    config.example.yaml, over VIGIA_ONE_* variables, see
                                    vigia.env.example)
  vigia-one -healthcheck            probe the local server (container healthcheck)
  vigia-one invites                 the invitations service (decision 0003; VIGIA_ONE_INVITES_*)
  vigia-one org add <slug> <name> [--central-id ID]
                                    create (or rename) an organization; ID is its organization
                                    id at the central sign-in, set once

  vigia-one org list
  vigia-one install add <org> <component> <name>
                                    an installation of an app at a client; prints its token once
  vigia-one install list [org]
  vigia-one install revoke <id>
  vigia-one install url <id> <http(s)-address> | install url <id> --clear
                                    the address of the app's own panel, linked on its page here
                                    (where alerts and notifications are set up; decision 0006)
  vigia-one user ...                local accounts (VIGIA_ONE_AUTH=local), as the family's apps
  vigia-one token add <name> --scope read --scope org:<slug> [--scope org:<slug>]... [--days N]
                                    a read API token (decision 0004) for the organizations named;
                                    prints it once
  vigia-one token list | token revoke <id>
`

func main() {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		if err := runCommand(os.Args[1:], os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	health := flag.Bool("healthcheck", false, "probe the local server and exit (for the container healthcheck)")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	if *health {
		os.Exit(healthcheck())
	}
	cfg, st, cf, err := startConfig()
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	tmpl, err := parseTemplates()
	if err != nil {
		log.Fatal(err)
	}
	s, err := newServer(cfg, st, tmpl)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              cfg.listen,
		Handler:           s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second, // a batch of up to 16 MiB from a slow link
		WriteTimeout:      30 * time.Second, // keep every handler's own budget below this
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if cf != nil {
		go cf.rl.Run(ctx, configEvery, func(f fileSettings) { s.applyConfig(cf, f) },
			func(err error) { log.Printf("config: new file refused, the last good one stays: %v", err) })
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()
	go func() { // batch ids are kept a week: long enough for any resend
		for {
			if err := st.pruneBatches(ctx, time.Now().Add(-7*24*time.Hour)); err != nil && ctx.Err() == nil {
				log.Printf("prune batches: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Hour):
			}
		}
	}()
	log.Printf("vigia-one %s listening on %s", version, cfg.listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// checkTokenOrgs refuses a new token that could read nothing (no org: scope) or names an
// organization that doesn't exist: a typo would otherwise wait silently for that slug.
func checkTokenOrgs(ctx context.Context, st *store, args []string) error {
	if len(args) == 0 || args[0] != "add" {
		return nil
	}
	n := 0
	for i := 1; i+1 < len(args); i++ {
		if args[i] != "--scope" {
			continue
		}
		if slug, ok := strings.CutPrefix(args[i+1], "org:"); ok {
			if _, err := st.orgs.Get(ctx, slug); err != nil {
				return fmt.Errorf("--scope %s: organization %q: %w", args[i+1], slug, err)
			}
			n++
		}
		i++
	}
	if n == 0 {
		return errors.New("a token reads only the organizations it names: add --scope read --scope org:<slug>")
	}
	return nil
}

func parseTemplates() (*template.Template, error) {
	t, err := template.New("").Funcs(funcs).Funcs(apidocs.Funcs).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return t.Parse(apidocs.Template)
}

func runCommand(args []string, stdin io.Reader, out io.Writer) error {
	if args[0] == "invites" { // its own settings; no database, no sign-in
		return runInvites()
	}
	cfg, get, words, st, err := commandConfig(args[0] == "user")
	if err != nil {
		return err
	}
	if st != nil {
		defer st.Close()
	}
	if args[0] == "user" {
		// the server's own sign-in config, so the accounts are the ones it signs in (the same
		// provider id and file, vigia.yaml included); only the address may be missing, as the
		// CLI never uses it
		getenv := func(k string) string {
			if v := get(k); v != "" || k != "VIGIA_ONE_BASE_URL" {
				return v
			}
			return "https://cli.invalid"
		}
		ac, err := authConfig(getenv, cfg.dataDir)
		if err != nil {
			return words(err)
		}
		l, ok := localProvider(ac)
		if !ok {
			return errors.New("no local accounts in this sign-in (VIGIA_ONE_AUTH=local, or a local provider in VIGIA_ONE_AUTH_CONFIG): accounts are managed at the provider")
		}
		l.Tokens = cfg.apiTokens() // deleting or disabling an account revokes its web tokens
		return l.CLI().Run(args[1:], stdin, out)
	}
	ctx, now := context.Background(), time.Now()
	if args[0] == "token" {
		if err := checkTokenOrgs(ctx, st, args[1:]); err != nil {
			return err
		}
		return auth.RunTokenCLI(cfg.apiTokens(), args[1:], out)
	}
	sub := ""
	if len(args) > 1 {
		sub = args[1]
	}
	switch args[0] + " " + sub {
	case "org add":
		rest, central := args[2:], ""
		if i := slices.Index(rest, "--central-id"); i >= 0 && i+1 < len(rest) {
			central = rest[i+1]
			rest = slices.Delete(slices.Clone(rest), i, i+2)
		}
		if len(rest) < 2 {
			return errors.New("usage: vigia-one org add <slug> <name> [--central-id ID]")
		}
		if err := st.orgs.Ensure(ctx, auth.Org{Slug: rest[0], Name: strings.Join(rest[1:], " "), ProviderID: central}, now); err != nil {
			return err
		}
		args = append(args[:2], rest...)
		fmt.Fprintf(out, "organization %s\n", args[2])
		return nil
	case "org list":
		list, err := st.orgs.List(ctx)
		if err != nil {
			return err
		}
		for _, o := range list {
			fmt.Fprintf(out, "%s\t%s\t%s\n", o.Slug, o.Name, o.ProviderID)
		}
		return nil
	case "install add":
		if len(args) < 5 {
			return errors.New("usage: vigia-one install add <org> <component> <name>")
		}
		in, token, err := st.addInstallation(ctx, args[2], args[3], strings.Join(args[4:], " "), now)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "installation %d: %s at %s (%s)\n", in.ID, in.Component, in.Org, in.Name)
		fmt.Fprintf(out, "token (shown once; put it in the app's VIGIA_CENTRAL_TOKEN):\n%s\n", token)
		return nil
	case "install list":
		o := ""
		if len(args) > 2 {
			o = args[2]
		}
		ins, err := st.installations(ctx, o)
		if err != nil {
			return err
		}
		for _, in := range ins {
			state := "never seen"
			if !in.LastSeenAt.IsZero() {
				state = "seen " + in.LastSeenAt.UTC().Format(time.RFC3339) + " " + in.AppVersion
			}
			if !in.RevokedAt.IsZero() {
				state = "revoked"
			}
			fmt.Fprintf(out, "%d\t%s\t%s\t%s\t%s\t%s\n", in.ID, in.Org, in.Component, in.Name, state, in.PanelURL)
		}
		return nil
	case "install revoke":
		if len(args) != 3 {
			return errors.New("usage: vigia-one install revoke <id>")
		}
		id, err := strconv.ParseInt(args[2], 10, 64)
		if err != nil {
			return errors.New("usage: vigia-one install revoke <id>")
		}
		if err := st.revokeInstallation(ctx, id, now); err != nil {
			return err
		}
		fmt.Fprintf(out, "installation %d revoked\n", id)
		return nil
	case "install url":
		if len(args) != 4 {
			return errors.New("usage: vigia-one install url <id> <http(s)-address> | install url <id> --clear")
		}
		id, err := strconv.ParseInt(args[2], 10, 64)
		if err != nil {
			return errors.New("usage: vigia-one install url <id> <http(s)-address> | install url <id> --clear")
		}
		u := args[3]
		if u == "--clear" {
			u = ""
		}
		if err := st.setPanelURL(ctx, id, u); err != nil {
			if errors.Is(err, errNotFound) {
				return fmt.Errorf("installation %d: none live with that id", id)
			}
			return err
		}
		if u == "" {
			fmt.Fprintf(out, "installation %d: panel link removed\n", id)
		} else {
			fmt.Fprintf(out, "installation %d: panel %s\n", id, u)
		}
		return nil
	}
	return fmt.Errorf("unknown command %q\n\n%s", strings.Join(args, " "), usage)
}
