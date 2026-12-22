"""What vigia needs at the central (Zitadel), made if missing. Idempotent; run by ./start.sh.

Reads the setup token from /pat-admin/admin.pat and writes /state/config/centraliza.yaml (every
setting, the panel's and the invitations service's: no secret, 0644), /state/panel.env and
/state/invites.env (the secrets, 0600) and /state/orgs (slug=id lines, for `centraliza org add`).

  - SMTP to Mailpit, active (made, not updated: Zitadel 4.22 breaks an SMTP update)
  - project "vigia", roles owner/admin/editor/viewer, role assertion on
  - OIDC web app (code flow, basic auth, roles in the ID token)
  - each organization in ORGS, with a project grant of the four roles
  - org "people" and the machine user "vigia-invites" with exactly IAM_OWNER_VIEWER,
    ORG_USER_MANAGER in people and ORG_USER_PERMISSION_EDITOR in each organization
  - the admin (admin@vigia.localhost) as vigia's global admin
"""
import datetime, json, os, sys, urllib.error, urllib.request

BASE = os.environ["ZITADEL_URL"]
HOST = os.environ["ZITADEL_HOST"]
VIGIA = os.environ["VIGIA_URL"].rstrip("/")
ORGS = [o.strip() for o in os.environ.get("ORGS", "demo").split(",") if o.strip()]
SMTP = os.environ.get("SMTP_HOST", "")
ROLES = ["owner", "admin", "editor", "viewer"]
EQ = "TEXT_QUERY_METHOD_EQUALS"
TOKEN = open("/pat-admin/admin.pat").read().strip()


def call(method, path, body=None, org=None):
    req = urllib.request.Request(BASE + path, method=method, data=json.dumps(body or {}).encode())
    for k, v in (("Authorization", "Bearer " + TOKEN), ("Content-Type", "application/json"),
                 ("Host", HOST), ("X-Forwarded-Proto", "http")):
        req.add_header(k, v)
    if org:
        req.add_header("x-zitadel-orgid", org)
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            return json.loads(r.read() or b"{}")
    except urllib.error.HTTPError as e:
        sys.exit(f"{method} {path}: {e.code} {e.read()[:300]!r}")


def first(res):
    r = res.get("result") or []
    return r[0] if r else None


def say(msg):
    print("  " + msg, flush=True)


def ensure_org(name):
    o = first(call("POST", "/admin/v1/orgs/_search", {"queries": [{"nameQuery": {"name": name, "method": EQ}}]}))
    if o:
        return o["id"]
    say("made org " + name)
    return call("POST", "/management/v1/orgs", {"name": name})["id"]


def ensure_member(path, uid, role, org=None):
    ms = call("POST", path + "/_search", {"queries": [{"userIdQuery": {"userId": uid}}]}, org=org).get("result", [])
    if not ms:
        call("POST", path, {"userId": uid, "roles": [role]}, org=org)
        say(f"gave {role}")


# e-mail: everything lands in Mailpit
if SMTP:
    cfgs = call("POST", "/admin/v1/smtp/_search").get("result", [])
    if not any(c.get("state") == "SMTP_CONFIG_ACTIVE" for c in cfgs):
        new = call("POST", "/admin/v1/smtp", {"senderAddress": "vigia@vigia.localhost", "senderName": "vigia",
                                             "tls": False, "host": SMTP, "user": "", "password": "",
                                             "description": "mailpit"})["id"]
        call("POST", f"/admin/v1/smtp/{new}/_activate")
        say("SMTP -> " + SMTP)

p = first(call("POST", "/management/v1/projects/_search", {"queries": [{"nameQuery": {"name": "vigia", "method": EQ}}]}))
if not p:
    p = {"id": call("POST", "/management/v1/projects", {"name": "vigia", "projectRoleAssertion": True})["id"]}
    say("made project vigia")
pid = p["id"]
have = {r["key"] for r in call("POST", f"/management/v1/projects/{pid}/roles/_search").get("result", [])}
if [k for k in ROLES if k not in have]:
    call("POST", f"/management/v1/projects/{pid}/roles/_bulk",
         {"roles": [{"key": k, "displayName": k} for k in ROLES if k not in have]})
    say("made roles")

secret_file = "/state/client_secret"
app = first(call("POST", f"/management/v1/projects/{pid}/apps/_search", {"queries": [{"nameQuery": {"name": "vigia", "method": EQ}}]}))
if not app:
    made = call("POST", f"/management/v1/projects/{pid}/apps/oidc", {
        "name": "vigia", "redirectUris": [VIGIA + "/auth/callback"], "postLogoutRedirectUris": [VIGIA + "/"],
        "responseTypes": ["OIDC_RESPONSE_TYPE_CODE"], "grantTypes": ["OIDC_GRANT_TYPE_AUTHORIZATION_CODE"],
        "appType": "OIDC_APP_TYPE_WEB", "authMethodType": "OIDC_AUTH_METHOD_TYPE_BASIC",
        "devMode": True,  # allows the http redirect URIs; off in production
        "idTokenRoleAssertion": True, "idTokenUserinfoAssertion": True, "accessTokenType": "OIDC_TOKEN_TYPE_BEARER"})
    client_id, secret, aid = made["clientId"], made["clientSecret"], made["appId"]
    say("made OIDC app")
else:
    client_id, aid = app["oidcConfig"]["clientId"], app["id"]
    secret = open(secret_file).read().strip() if os.path.exists(secret_file) else None
    if not secret:
        secret = call("POST", f"/management/v1/projects/{pid}/apps/{aid}/oidc_config/_generate_client_secret")["clientSecret"]

orgs = {}
for name in ORGS:
    oid = orgs[name] = ensure_org(name)
    if not [g for g in call("POST", f"/management/v1/projects/{pid}/grants/_search").get("result", []) if g.get("grantedOrgId") == oid]:
        call("POST", f"/management/v1/projects/{pid}/grants", {"grantedOrgId": oid, "roleKeys": ROLES})
        say("granted the project to " + name)

admin = first(call("POST", "/management/v1/users/_search",
                  {"queries": [{"emailQuery": {"emailAddress": "admin@vigia.localhost", "method": EQ}}]}))
if not admin:
    sys.exit("no user admin@vigia.localhost at the central")
admin_org = admin["details"]["resourceOwner"]

people = ensure_org("people")
u = first(call("POST", "/management/v1/users/_search", {"queries": [{"userNameQuery": {"userName": "vigia-invites", "method": EQ}}]}))
iuid = u["id"] if u else call("POST", "/management/v1/users/machine", {
    "userName": "vigia-invites", "name": "vigia invitations", "accessTokenType": "ACCESS_TOKEN_TYPE_BEARER"})["userId"]
ensure_member("/admin/v1/members", iuid, "IAM_OWNER_VIEWER")
ensure_member("/management/v1/orgs/me/members", iuid, "ORG_USER_MANAGER", org=people)
for oid in orgs.values():
    ensure_member("/management/v1/orgs/me/members", iuid, "ORG_USER_PERMISSION_EDITOR", org=oid)
tok_file = "/state/invites_central_token"
itok = open(tok_file).read().strip() if os.path.exists(tok_file) else ""
if not itok:
    exp = (datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(days=365)).strftime("%Y-%m-%dT%H:%M:%SZ")
    itok = call("POST", f"/management/v1/users/{iuid}/pats", {"expirationDate": exp})["token"]
    say("made the invitations' token")

os.umask(0o077)
def write(name, text):
    with open("/state/" + name, "w") as f:
        f.write(text)

write("client_secret", secret + "\n")
write("invites_central_token", itok + "\n")
write("panel.env", f"""CENTRALIZA_CLIENT_SECRET={secret}
""")
# every setting that is not a secret (decisions 0010, 0011): no secret in it, so readable by the
# container user (65532), in a directory of its own that the compose mounts in both containers
os.makedirs("/state/config", mode=0o755, exist_ok=True)
os.chmod("/state/config", 0o755)
write("config/centraliza.yaml", f"""# written by bootstrap.py
base_url: http://localhost:18180
lang: en
invites:
  url: http://invites:8080
sign_in:
  type: oidc
  client_id: "{client_id}"
  global_admins: ["oidc:{admin["id"]}"]
  oidc:
    issuer: http://localhost:18181
    scopes: [openid, profile, email]
    org_roles_claim: "urn:zitadel:iam:org:project:{pid}:roles"
    end_session: true
    prompt: login
invites_service:
  central_url: {BASE}
  central_host: {HOST}
  project: "{pid}"
  people_org: "{people}"
  admin_org: "{admin_org}"
  login_url: http://{HOST}
  global_admins: ["{admin["id"]}"]
""")
os.chmod("/state/config/centraliza.yaml", 0o644)
write("invites.env", f"""CENTRALIZA_INVITES_CENTRAL_TOKEN={itok}
""")
for old in ("vigia.env", "config/vigia.yaml"):  # 0.14's names: 1.0 reads neither
    if os.path.exists("/state/" + old):
        os.remove("/state/" + old)
write("orgs", "".join(f"{k}={v}\n" for k, v in orgs.items()))
say("wrote state/config/centraliza.yaml, state/panel.env, state/invites.env, state/orgs")
