# Sign-in with Zitadel

vigia signs people in through a central identity provider. Any OIDC provider that puts roles
per organization in the ID token works; this guide is for [Zitadel](https://zitadel.com), the
one we run (4.22). It covers installing Zitadel, the objects vigia needs in it, the optional
invitations service and the platform's settings.

To try it all on your machine first, [examples/stack](../examples/stack/) brings up vigia,
Zitadel and a mail catcher with one command, made the way this guide describes.

Names used below, replace them with yours:

| Example | What it is |
|---|---|
| `id.example.org` | Zitadel (the "central"): login, console, OIDC issuer |
| `vigia.example.org` | the vigia platform |
| `mail.example.org` | your SMTP server |

## Contents

1. [Install Zitadel](#1-install-zitadel)
2. [Instance settings: lockout and e-mail](#2-instance-settings-lockout-and-e-mail)
3. [The objects vigia needs](#3-the-objects-vigia-needs)
4. [The platform's settings](#4-the-platforms-settings)
5. [The invitations service (optional)](#5-the-invitations-service-optional)
6. [A WAF in front](#6-a-waf-in-front)
7. [Checks and common problems](#7-checks-and-common-problems)

## 1. Install Zitadel

Two containers from the same release, always on the same version:

- `ghcr.io/zitadel/zitadel` (the API, the console and OIDC);
- `ghcr.io/zitadel/zitadel-login` (login v2, Next.js).

Both behind one HTTPS reverse proxy: `/ui/v2/login` goes to the login, everything else to the
API.

### Database

PostgreSQL. Give Zitadel its own database and a role that owns it, **not a superuser**. Since the
role cannot create databases or roles, Zitadel's own `init` would fail at those steps: create the
database and role yourself, then run only the schema step once, on the empty database:

```sh
psql -c "CREATE ROLE zitadel LOGIN PASSWORD '...'"
psql -c "CREATE DATABASE zitadel OWNER zitadel"
docker compose run --rm --no-deps central-api init zitadel    # once, empty database only
```

and start the API with `start-from-setup` (not `start-from-init`).

### Secrets

| Secret | Notes |
|---|---|
| master key | **exactly 32 characters** (`openssl rand -hex 16`). It encrypts the instance's keys: losing it loses the instance. Keep a copy outside the host. |
| first admin password | only used on the first start; the admin must change it at first sign-in |
| login cookie secret | random, for the login container |

Keep them in env files readable only by root (`/etc/zitadel/api.env`, `/etc/zitadel/login.env`),
never in the compose file or the repository.

### docker-compose.yml

```yaml
name: central

services:
  central-api:
    image: ghcr.io/zitadel/zitadel:v4.22.1
    restart: unless-stopped
    user: "1000:1000"
    command: start-from-setup --masterkeyFromEnv
    env_file: /etc/zitadel/api.env   # ZITADEL_MASTERKEY, ZITADEL_DATABASE_POSTGRES_DSN,
                                     # ZITADEL_FIRSTINSTANCE_ORG_HUMAN_PASSWORD
    environment:
      ZITADEL_PORT: 8080
      ZITADEL_EXTERNALDOMAIN: id.example.org
      ZITADEL_EXTERNALPORT: 443
      ZITADEL_EXTERNALSECURE: "true"
      ZITADEL_TLS_ENABLED: "false"          # TLS ends at the reverse proxy

      # first start only (empty database); later changes go through the API or the console
      ZITADEL_FIRSTINSTANCE_INSTANCENAME: vigia
      ZITADEL_FIRSTINSTANCE_DEFAULTLANGUAGE: en
      ZITADEL_FIRSTINSTANCE_ORG_NAME: vigia          # the administrators' organization
      ZITADEL_FIRSTINSTANCE_ORG_HUMAN_USERNAME: admin
      ZITADEL_FIRSTINSTANCE_ORG_HUMAN_FIRSTNAME: Admin
      ZITADEL_FIRSTINSTANCE_ORG_HUMAN_LASTNAME: vigia
      ZITADEL_FIRSTINSTANCE_ORG_HUMAN_EMAIL_ADDRESS: admin@example.org
      ZITADEL_FIRSTINSTANCE_ORG_HUMAN_EMAIL_VERIFIED: "true"
      ZITADEL_FIRSTINSTANCE_ORG_HUMAN_PASSWORDCHANGEREQUIRED: "true"
      # a setup token (instance owner) for the steps below; move it off the host afterwards
      ZITADEL_FIRSTINSTANCE_ORG_MACHINE_MACHINE_USERNAME: setup
      ZITADEL_FIRSTINSTANCE_ORG_MACHINE_MACHINE_NAME: setup
      ZITADEL_FIRSTINSTANCE_ORG_MACHINE_PAT_EXPIRATIONDATE: "2027-03-31T00:00:00Z"
      ZITADEL_FIRSTINSTANCE_PATPATH: /zitadel/api/admin.pat
      # the login container's own token
      ZITADEL_FIRSTINSTANCE_LOGINCLIENTPATPATH: /zitadel/api/login-client.pat
      ZITADEL_FIRSTINSTANCE_ORG_LOGINCLIENT_MACHINE_USERNAME: login-client
      ZITADEL_FIRSTINSTANCE_ORG_LOGINCLIENT_MACHINE_NAME: login v2
      ZITADEL_FIRSTINSTANCE_ORG_LOGINCLIENT_PAT_EXPIRATIONDATE: "2099-01-01T00:00:00Z"

      # invitation only, a second factor for everyone, login v2
      ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_ALLOWREGISTER: "false"
      ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_FORCEMFA: "true"
      ZITADEL_DEFAULTINSTANCE_LOGINPOLICY_FORCEMFALOCALONLY: "false"
      ZITADEL_DEFAULTINSTANCE_FEATURES_LOGINV2_REQUIRED: "true"
      ZITADEL_DEFAULTINSTANCE_FEATURES_LOGINV2_BASEURI: https://id.example.org/ui/v2/login/
      ZITADEL_OIDC_DEFAULTLOGINURLV2: https://id.example.org/ui/v2/login/login?authRequest=
      ZITADEL_OIDC_DEFAULTLOGOUTURLV2: https://id.example.org/ui/v2/login/logout?post_logout_redirect=
      ZITADEL_SAML_DEFAULTLOGINURLV2: https://id.example.org/ui/v2/login/login?samlRequest=
      # only if the sender's domain differs from the external domain (e.g. id@example.org)
      ZITADEL_DEFAULTINSTANCE_DOMAINPOLICY_SMTPSENDERADDRESSMATCHESINSTANCEDOMAIN: "false"
    ports: ["127.0.0.1:8091:8080"]
    volumes: ["/var/lib/zitadel/api:/zitadel/api:rw"]
    read_only: true
    tmpfs: ["/tmp:size=32m"]
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    healthcheck:
      test: ["CMD", "/app/zitadel", "ready"]
      interval: 10s
      retries: 12
      start_period: 30s

  central-login:
    image: ghcr.io/zitadel/zitadel-login:v4.22.1
    restart: unless-stopped
    env_file: /etc/zitadel/login.env   # ZITADEL_SESSION_COOKIE_SECRET
    environment:
      ZITADEL_API_URL: http://central-api:8080
      NEXT_PUBLIC_BASE_PATH: /ui/v2/login
      ZITADEL_SERVICE_USER_TOKEN_FILE: /zitadel/login/login-client.pat
      CUSTOM_REQUEST_HEADERS: Host:id.example.org,X-Forwarded-Proto:https
    ports: ["127.0.0.1:8092:3000"]
    volumes: ["/var/lib/zitadel/login:/zitadel/login:ro"]
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    depends_on:
      central-api: {condition: service_healthy}
```

Order of the first start:

1. Start `central-api` and wait until it is healthy. It writes `admin.pat` and
   `login-client.pat` into `/var/lib/zitadel/api`.
2. Copy only `login-client.pat` into `/var/lib/zitadel/login` (readable by the login
   container's group, 0440) and start `central-login`. The login never sees the setup token.
3. Move `admin.pat` to your secret store and delete it from the host (`shred -u`). Every API call
   below uses it.

### Reverse proxy

```nginx
server {
  listen 443 ssl;
  server_name id.example.org;
  # ... certificate, TLS settings
  client_max_body_size 5m;
  proxy_set_header Host id.example.org;        # fixed: Zitadel answers only its external domain
  proxy_set_header X-Forwarded-Proto https;
  proxy_set_header X-Forwarded-For $remote_addr;
  proxy_http_version 1.1;

  location = / { return 302 /ui/v2/login/; }
  location /debug/ { return 404; }
  location /ui/v2/login { proxy_pass http://127.0.0.1:8092; }
  location / { proxy_pass http://127.0.0.1:8091; }
}
```

## 2. Instance settings: lockout and e-mail

All calls use the setup token. Calling the API on the host itself works if you send the
external host name:

```sh
# METHOD PATH [BODY]. The token comes from $T (read it from your secret store, never type it
# on the command line); ORG=<org id> makes a /management call act in that organization.
api() {
  curl -s -X "$1" -H "Host: id.example.org" -H "X-Forwarded-Proto: https" \
    -H "Authorization: Bearer $T" -H "Content-Type: application/json" \
    ${ORG:+-H "x-zitadel-orgid: $ORG"} --data-binary "${3:-"{}"}" "http://127.0.0.1:8091$2"
}
```

**Lockout** after 10 wrong passwords or codes:

```sh
api PUT /admin/v1/policies/password/lockout '{"maxPasswordAttempts":"10","maxOtpAttempts":"10"}'
```

**SMTP** (invitations and password resets need it). Make it through the API, not the
environment. Two problems we hit on Zitadel 4.22:

- a password given through the environment is never applied;
- updating an existing SMTP config that carries a password breaks it. Create a new config,
  activate it, then delete the old ones.

```sh
new=$(api POST /admin/v1/smtp '{"senderAddress":"id@example.org","senderName":"vigia",
  "tls":true,"host":"mail.example.org:587","user":"id@example.org","password":"...",
  "description":"id@example.org"}' | jq -r .id)
api POST "/admin/v1/smtp/$new/_activate"
api POST /admin/v1/smtp/_search | jq -r '.result[].id'   # delete the others: DELETE /admin/v1/smtp/<id>
```

**E-mail texts** (optional). The default invitation text says nothing about vigia. Change the
`invite_user` message in each language with
`PUT /admin/v1/text/message/invite_user/<lang>` (fields `title`, `preHeader`, `subject`,
`greeting`, `text`, `buttonText`). Tell people where to sign in afterwards: "then sign in at
vigia.example.org with this e-mail". `{{.ApplicationName}}` is the name the invitations
service sends (`vigia` by default, see section 5).

## 3. The objects vigia needs

Make them in the console or with the API calls below (`/management/v1/...` acts in the setup
token's organization unless `x-zitadel-orgid` says otherwise).

### Project and roles

A project `vigia` in the administrators' organization, with **role assertion** on and four
roles:

```sh
pid=$(api POST /management/v1/projects '{"name":"vigia","projectRoleAssertion":true}' | jq -r .id)
api POST /management/v1/projects/$pid/roles/_bulk '{"roles":[
  {"key":"owner","displayName":"owner"},{"key":"admin","displayName":"admin"},
  {"key":"editor","displayName":"editor"},{"key":"viewer","displayName":"viewer"}]}'
```

### The OIDC application

A web app, code flow, client secret by basic auth, **roles in the ID token**:

```sh
api POST /management/v1/projects/$pid/apps/oidc '{
  "name": "vigia.example.org",
  "redirectUris": ["https://vigia.example.org/auth/callback"],
  "postLogoutRedirectUris": ["https://vigia.example.org/"],
  "responseTypes": ["OIDC_RESPONSE_TYPE_CODE"],
  "grantTypes": ["OIDC_GRANT_TYPE_AUTHORIZATION_CODE"],
  "appType": "OIDC_APP_TYPE_WEB",
  "authMethodType": "OIDC_AUTH_METHOD_TYPE_BASIC",
  "idTokenRoleAssertion": true,
  "idTokenUserinfoAssertion": true,
  "accessTokenType": "OIDC_TOKEN_TYPE_BEARER",
  "devMode": false}'
```

The answer has `clientId` and `clientSecret`. The secret is shown only once: store it right
away. A new one: `POST .../apps/<appId>/oidc_config/_generate_client_secret` (the old one stops
working).

### Client organizations

One Zitadel organization per vigia organization, each with a **project grant** of the four
roles. That grant is what lets the organization's people hold vigia roles:

```sh
oid=$(api POST /management/v1/orgs '{"name":"acme"}' | jq -r .id)
api POST /management/v1/projects/$pid/grants "{\"grantedOrgId\":\"$oid\",\"roleKeys\":[\"owner\",\"admin\",\"editor\",\"viewer\"]}"
```

Then bind it in vigia once, with the id the central gave it (the binding never moves):

```sh
centraliza org add acme "Acme" --central-id <oid>
```

### Who is a global admin

The administrators' organization (where the first admin lives) holds no client data. To let
someone in every organization, put their central user id in centraliza.yaml's
`sign_in.global_admins` (`oidc:<user id>`). Use exact accounts, never a group.

## 4. The platform's settings

In `centraliza.yaml` (`CENTRALIZA_CONFIG`; every key in `config.example.yaml`):

```yaml
base_url: https://vigia.example.org
sign_in:
  type: oidc
  client_id: "<clientId>"
  global_admins: ["oidc:<user id>"]
  oidc:
    issuer: https://id.example.org
    scopes: [openid, profile, email]
    org_roles_claim: "urn:zitadel:iam:org:project:<project id>:roles"
    end_session: true     # "sign out" also ends the central's session
    prompt: login         # always ask for the password
```

And the secrets in the environment:

```sh
CENTRALIZA_SECRET=...                       # 32+ random characters
CENTRALIZA_CLIENT_SECRET=<clientSecret>
```

- **`org_roles_claim`** must be the project's own claim, with its id. The generic
  `urn:zitadel:iam:org:project:roles` mixes every project the person has roles in.
- **`end_session: true`** needs `https://vigia.example.org/` registered as a post-logout
  redirect URI (done above).
- **`prompt`**: without it, Zitadel signs the browser back in with the last account at once.
  Someone who shares a computer, or switches accounts, cannot leave. `login` always asks for
  the password; `select_account` shows the accounts signed in, with "another account".

## 5. The invitations service (optional)

With it, owners and admins get `/<org>/people`: invite by e-mail, change roles, remove access
(decision [0003](decisions/0003-invitations.md)). It is `centraliza invites`, the same image
with another command, on a private network: **it is the only holder of a token that can change
the central**. The public platform never calls the central's API.

### At the central

1. An organization for the people the service creates (e.g. `people`). A person invited to
   several vigia organizations has one account, and gets roles through the grants.
2. A machine user `vigia-invites` in the administrators' organization, with **exactly** these
   memberships (measured on 4.22: nothing less works, nothing more is needed):

   | Where | Role |
   |---|---|
   | the instance | `IAM_OWNER_VIEWER` |
   | the people organization | `ORG_USER_MANAGER` |
   | each client organization | `ORG_USER_PERMISSION_EDITOR` |

   ```sh
   uid=$(api POST /management/v1/users/machine '{"userName":"vigia-invites","name":"vigia invitations",
     "accessTokenType":"ACCESS_TOKEN_TYPE_BEARER"}' | jq -r .userId)
   api POST /admin/v1/members "{\"userId\":\"$uid\",\"roles\":[\"IAM_OWNER_VIEWER\"]}"
   ORG=<people org id> api POST /management/v1/orgs/me/members "{\"userId\":\"$uid\",\"roles\":[\"ORG_USER_MANAGER\"]}"
   ORG=<client org id> api POST /management/v1/orgs/me/members "{\"userId\":\"$uid\",\"roles\":[\"ORG_USER_PERMISSION_EDITOR\"]}"
   api POST /management/v1/users/$uid/pats '{"expirationDate":"2027-12-31T00:00:00Z"}'   # its token
   ```

   Each new client organization needs its own `ORG_USER_PERMISSION_EDITOR` line.

### The container

The repository's [`docker-compose.yml`](../docker-compose.yml) already runs it (service `invites`,
settings in `config/centraliza.yaml`, secrets in `invites.env`, README > Install). By hand:

```sh
docker network create --internal centraliza-invites    # platform <-> service only
docker run -d --name centraliza-invites --restart unless-stopped \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  --network centraliza-invites --env-file /etc/centraliza/invites.env \
  -v /etc/centraliza/config:/config:ro \
  registry.gutocarvalho.net/images/centraliza:<X.Y.Z-BUILD> invites
docker network connect <the central's network> centraliza-invites   # reaches central-api:8080
docker network connect centraliza-invites centraliza                # the platform reaches the service
```

No published port. `/etc/centraliza/invites.env` holds only where it runs and its two secrets:

```sh
CENTRALIZA_LISTEN=:8080
CENTRALIZA_CONFIG=/config/centraliza.yaml
CENTRALIZA_INVITES_TOKEN=...                       # 32+ random characters, the same in the platform
CENTRALIZA_INVITES_CENTRAL_TOKEN=<vigia-invites' token>
```

and its settings are a section of the platform's own `centraliza.yaml` (read at start: restart
the service after a change):

```yaml
invites_service:
  central_url: http://central-api:8080
  central_host: id.example.org                     # the Host header, when the URL is internal
  project: "<project id>"
  people_org: "<people org id>"
  admin_org: "<administrators' org id>"            # never touched by invitations
  login_url: https://id.example.org                # the invitation link goes to its login v2
  global_admins: ["<user id>"]
  # app_name: vigia                                # the name in the e-mail
  # per_org_hour: 20
  # total_hour: 100
```

And on the platform's side, in `centraliza.yaml` and its env:

```yaml
invites:
  url: http://centraliza-invites:8080
```

```sh
CENTRALIZA_INVITES_TOKEN=<the same value>
```

The invitation e-mail links to
`<LOGIN_URL>/ui/v2/login/verify?code=…&userId=…&organization=…&invite=true`: the person sets a
password and a second factor at the central, then signs in to vigia.

## 6. A WAF in front

If a WAF with the OWASP Core Rule Set sits in front of Zitadel, two things are blocked by rule
920420 (content type not allowed) with the default list:

- login v2 (Next.js server actions) posts `text/plain` under `/ui/v2/login/`;
- the console speaks gRPC-web (`application/grpc-web+proto`) on
  `/zitadel.<package>.v<n>.<Name>Service/<Method>`.

Widen the allowed content types only on those paths, and keep the rule on. With ModSecurity,
a phase-1 rule that runs before the CRS sets the list:

```
SecRule REQUEST_FILENAME "@rx ^/(?:ui/v2/login/[A-Za-z0-9/_-]*|zitadel\.[a-z0-9_.]+\.v[0-9a-z]+\.[A-Za-z]+Service/[A-Za-z]+)$" \
  "id:1092042,phase:1,pass,nolog,t:none,t:urlDecodeUni,t:normalisePath,\
   setvar:'tx.allowed_request_content_type=|application/x-www-form-urlencoded| |multipart/form-data| |text/xml| |application/xml| |application/soap+xml| |application/json| |text/plain| |application/grpc-web+proto| |application/grpc-web-text| |application/proto|'"
```

Also, the redirect parameters carry URLs, which rule 930120 can flag:
`SecRuleUpdateTargetById 930120 "!ARGS:redirect_uri|!ARGS:post_logout_redirect_uri|!ARGS:redir"`.

The login and the console load many JavaScript chunks at once: a rate limit around 30
requests per second per address avoids false blocks.

## 7. Checks and common problems

```sh
curl -s https://id.example.org/.well-known/openid-configuration | jq -r .issuer   # https://id.example.org
curl -s -o /dev/null -w '%{http_code}\n' https://id.example.org/ui/v2/login/loginname   # 200
curl -s -o /dev/null -w '%{http_code}\n' https://vigia.example.org/healthz              # 200
```

| Symptom | Cause |
|---|---|
| "Instance not found" or 404 from Zitadel | the `Host` that reached it is not `ZITADEL_EXTERNALDOMAIN`: fix the proxy's `proxy_set_header Host` |
| Signed in, but vigia shows no organization | no role in a granted organization, or `ORG_ROLES_CLAIM` without the project id, or role assertion off (project or app) |
| "Sign in" brings the last account back without asking | `sign_in.oidc.prompt` unset: use `login` |
| Sign out returns signed in | `END_SESSION=on` without the post-logout redirect URI registered |
| Invitations accepted but no e-mail arrives | no active SMTP config, or a config updated in place (section 2) |
| The login page or the console fails behind the WAF | section 6 |
| Inviting an address fails with "Domain is already reserved" | the address's domain is a verified domain of another Zitadel organization (e.g. the administrators'): Zitadel refuses that user name elsewhere |
| The people page is missing | the platform has no `invites.url` in centraliza.yaml or no `CENTRALIZA_INVITES_TOKEN`, or the service is down (`docker logs centraliza-invites`) |
