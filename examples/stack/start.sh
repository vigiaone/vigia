#!/usr/bin/env bash
# Brings up vigia and its sign-in on this machine, ready to use. Safe to run again.
#   ./start.sh          everything, plus a demo installation with one atualiza round
#   docker compose --profile app down        stop (keeps the data)
#   docker compose --profile app down -v && rm -rf state .env   start over
set -euo pipefail
cd "$(dirname "$0")"

rnd() { openssl rand -hex "$1"; }
[ -f .env ] || cp .env.example .env
fill() { # KEY VALUE: only when empty
  if grep -qE "^$1=$" .env; then
    sed -i.bak -E "s|^$1=$|$1=$2|" .env && rm -f .env.bak
  fi
}
fill POSTGRES_PASSWORD "$(rnd 16)"
fill ZITADEL_DB_PASSWORD "$(rnd 16)"
fill VIGIA_DB_PASSWORD "$(rnd 16)"
fill ZITADEL_MASTERKEY "$(rnd 16)"        # 32 hex characters
fill LOGIN_COOKIE_SECRET "$(rnd 24)"
fill VIGIA_SECRET "$(rnd 32)"
fill INVITES_TOKEN "$(rnd 32)"
fill ADMIN_PASSWORD "Vigia-$(rnd 6)!"
chmod 600 .env
mkdir -p state && chmod 700 state

echo "== Zitadel, database, mail"
docker compose up -d --wait db zitadel login edge mailpit

echo "== what vigia needs at the central"
docker compose --profile setup run --rm bootstrap

echo "== vigia"
docker compose --profile app up -d --wait vigia invites 2>/dev/null || docker compose --profile app up -d vigia invites
for _ in $(seq 1 60); do curl -sf -o /dev/null http://localhost:18180/healthz 2>/dev/null && break; sleep 1; done

v() { docker compose --profile app exec -T vigia /centraliza "$@"; }
while IFS='=' read -r slug cid; do
  grep -q "^$slug\b" <<<"$(v org list 2>/dev/null)" || v org add "$slug" "$slug" --central-id "$cid"
done < state/orgs

# a demo installation of atualiza in the first organization, with one round, so the pages
# have something to show
org=$(head -1 state/orgs | cut -d= -f1)
if [ ! -s state/demo-token ]; then
  v install add "$org" atualiza "atualiza (demo)" | grep -oE '[A-Za-z0-9_-]{40,}' | head -1 > state/demo-token
fi
if [ ! -e state/demo-sent ] && [ -s state/demo-token ]; then
  now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  curl -sf -o /dev/null -X POST http://localhost:18180/api/ingest/v1/atualiza \
    -H "Authorization: Bearer $(cat state/demo-token)" -H 'Content-Type: application/json' --data-binary @- <<JSON && touch state/demo-sent && echo "  demo round sent"
{"schema":1,"component":"atualiza","app_version":"demo","instance":"demo","batch_id":"$(rnd 16)","sent_at":"$now",
 "items":[{"kind":"round","key":"last","at":"$now","data":{"at":"$now","total":42,"behind":2,"major":1,"new":1,
 "updates":[{"name":"example/app","image":"docker.io/example/app","tag":"1.4.2","latest":"2.0.1","level":"major","data":true,"new":true,"where":["k8s:app"],"from":["k8s"]},
 {"name":"example/cache","image":"ghcr.io/example/cache","tag":"7.2.1","latest":"7.4.0","level":"minor","where":["host-a"],"from":["ssh"]}]}}]}
JSON
fi

cat <<MSG

Ready.
  vigia      http://localhost:18180/$org/   sign in as admin@vigia.localhost, password ADMIN_PASSWORD in .env
  Zitadel    http://localhost:18181/ui/console/
  e-mails    http://localhost:18125
MSG
