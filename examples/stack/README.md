# vigia on your machine

Everything vigia needs, in containers, ready in about a minute: the platform, its sign-in
(Zitadel with login v2), the invitations service, PostgreSQL and a mail catcher. Made to try
vigia out and to develop it. For production, see [docs/zitadel.md](../../docs/zitadel.md).

```sh
./start.sh
```

| Address | What |
|---|---|
| http://localhost:18180/demo/ | vigia: sign in as `admin@vigia.localhost`, password `ADMIN_PASSWORD` in `.env` |
| http://localhost:18181/ui/console/ | Zitadel's console |
| http://localhost:18125 | Mailpit: the invitations land here |

What `start.sh` does, and does again safely:

1. writes `.env` with random secrets (the first time only);
2. starts PostgreSQL, Zitadel, its login, the edge and Mailpit;
3. runs `bootstrap.py`, which makes at Zitadel what vigia needs: the SMTP config, the project
   and its roles, the OIDC app, the organizations in `ORGS` with their grants, the people
   organization and the invitations' machine user with its minimal roles. It writes vigia's
   settings (the invitations service's too) to `state/config/centraliza.yaml` and the secrets and tokens to `state/` (0600);
4. starts vigia and the invitations service, binds the organizations and makes a demo atualiza
   installation with one round, so the pages have something to show.

Try an invitation on `/demo/people`, with an address outside `vigia.localhost` (that domain
belongs to the administrators' organization, and Zitadel refuses it for anyone else): the
e-mail shows up in Mailpit.

Connect a real app with the steps in [docs/integration.md](../../docs/integration.md), using
`http://localhost:18180` as the URL from the same machine.

```sh
docker compose --profile app down                         # stop, keep the data
docker compose --profile app down -v && rm -rf state .env  # start over
VIGIA_IMAGE=centraliza:local ./start.sh                     # with an image built from this repository
```

**How it fits together.** Plain http is accepted only on `localhost`, so every address is a
port on localhost. The OIDC issuer has to be the same URL for the browser and for vigia, so
vigia runs in the edge container's network: there, `localhost:18181` is the edge, which sends
`/ui/v2/login` to the login and the rest to Zitadel.

**Not for production:** plain http, no second factor, the OIDC app in development mode
(needed for http redirect addresses), everything on one host.
