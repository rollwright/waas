# The WaaS UI

The WaaS UI shows every delivery WaaS records: what each environment runs now, deliveries per day, each service's history, and the recent deliveries with their commit, image and run. Each `waas deliver` records itself there; people read it in a browser.

> [!TIP]
> **You don't need the UI to have the data.** Already keep deliveries somewhere (a metrics store, a data warehouse, an internal portal)? Point `WAAS_METRICS_URL` at an endpoint of yours and every record is POSTed there instead; [Recording deliveries](reference/environment.md#recording-deliveries) has the format.

Run the WaaS UI when you want a page to look at with nothing to build.

It is one binary, `waas-ui`, and one image, `ghcr.io/rollwright/waas-ui`, with the frontend built in, a Helm chart, `oci://ghcr.io/rollwright/charts/waas-ui`, and the chart as one file for `kubectl apply`; all are released together, the same version.

> [!WARNING]
> **Without a database, deliveries are lost when the UI restarts.** It keeps them in memory: enough to try it. Give it a PostgreSQL database to keep a history; it creates its table on start.

## Try it on your machine

```sh
make run-ui          # builds it, runs it on :8080 in memory, prints a key to record with
make run-ui SEED=1   # the same, with thirty sample deliveries to look at
```

`PORT=9090` serves elsewhere; `LOGIN=login.yaml` signs people in to read ([Who may read](#who-may-read)). Ctrl-C stops it, and its deliveries go with it.

## Install it on Kubernetes

Without Helm, apply the release's file. It runs in memory, its API keys from a Secret `waas-ui-keys`, in the current namespace:

```sh
kubectl create secret generic waas-ui-keys --from-literal=ci="$(openssl rand -hex 32)"
kubectl apply -f https://github.com/rollwright/waas/releases/download/v1.2.3/waas-ui.yaml
kubectl port-forward svc/waas-ui 8080:80
```

With Helm, for a database, OIDC, sign-in and an ingress:

```sh
helm install waas-ui oci://ghcr.io/rollwright/charts/waas-ui --version 1.2.3 -f values.yaml
```

```yaml
database:
  secret: { name: waas-ui-db, key: uri } # a Secret holding postgres://...
keys:
  secret: waas-ui-keys # API keys, below; optional with OIDC
oidc:
  issuers: # trusted OIDC issuers, below; optional with keys
    - name: github
      url: https://token.actions.githubusercontent.com
      audience: waas-ui
      claims: { repository_owner: [acme] }
login:
  sessionKey: { secret: waas-ui-login } # key session-key, below
  providers: # who signs in to read, below
    - name: github
      title: GitHub
      type: github
      clientID: Ov23li...
      clientSecret: { secret: waas-ui-login, key: github }
      orgs: [acme]
ingress:
  enabled: true
  host: waas.example.com
  tls: { secretName: waas-ui-tls }
```

The chart's [`values.yaml`](../charts/waas-ui/values.yaml) lists every option. Without `database`, it runs in memory, and one replica only: each pod would keep its own. More than one replica also needs `login.sessionKey`, so a session holds on every pod. Without `login`, put what guards reading in the ingress' annotations; pipelines record at `/api/record`, which gets an Ingress of its own without them (`ingress.record`), so the guard doesn't stop them and the UI checks their key or token. The pod runs as non-root on a read-only filesystem; `/readyz` (the database answers) is its readiness and `/healthz` its liveness, so a database outage takes it out of service without restarting it.

## Run it

```sh
waas-ui --database-url postgres://waas:…@db:5432/waas --keys-dir /etc/waas-ui/keys --oidc-config /etc/waas-ui/oidc.yaml
```

| Flag | Variable | |
| --- | --- | --- |
| `--port`, `-p` | `WAAS_UI_SERVE_PORT` | The port served: `8080` (the default), `:8080` or `host:8080` |
| `--database-url` | `WAAS_UI_DATABASE_URL` | The PostgreSQL database, `postgres://...`. Without one, deliveries are kept in memory and lost when it stops |
| `--keys-dir` | `WAAS_UI_KEYS_DIR` | A directory of API keys (below) |
| `--oidc-config` | `WAAS_UI_OIDC_CONFIG` | The OIDC issuers whose tokens are trusted (below) |
| `--login-config` | `WAAS_UI_LOGIN_CONFIG` | The providers people sign in with to read (below). Without it, reading is open |
| | `WAAS_UI_SESSION_KEY` | The key sessions are signed with, 32 characters or more. Without it, a random one: everyone signs in again when the UI restarts |

At least one of `--keys-dir` and `--oidc-config` is required. `/healthz` answers while the process runs; `/readyz` once the database answers.

## Who may read

With `--login-config`, people sign in to read: a page with a button per provider, like Argo CD's, then their name and **Sign out** at the top. GitHub admits members of the orgs or teams listed; any OpenID Connect provider (GitLab, Google, Keycloak, Microsoft Entra, Okta) admits those whose ID token carries the claims listed.

```yaml
url: https://waas.example.com # where providers send people back to
sessionHours: 12 # how long a sign-in lasts; 12 by default
providers:
  - name: github
    title: GitHub
    type: github
    clientID: Ov23li...
    clientSecretEnv: WAAS_UI_LOGIN_GITHUB_CLIENT_SECRET
    orgs: [acme] # and/or teams: [acme/platform]
  - name: gitlab
    title: GitLab
    type: oidc
    issuer: https://gitlab.com
    clientID: 0a1b...
    clientSecretEnv: WAAS_UI_LOGIN_GITLAB_CLIENT_SECRET
    claims:
      groups_direct: [acme/platform] # a claim is one of the values, or a list holding one
```

- Make an OAuth application at each provider with the callback `<url>/auth/callback/<name>`: `https://waas.example.com/auth/callback/github`. GitHub's asks for `read:org`, to see private memberships too.
- `clientSecretEnv` names the environment variable holding the application's secret, so the file holds none; the chart sets them from `clientSecret`.
- `orgs`/`teams` (GitHub) and `claims` (OIDC) are required: without them, anyone with an account there could read. For OIDC, `scopes` asks for more than `profile` and `email`, such as `groups`.
- GitHub Enterprise Server: `url: https://github.example.com`.

A session is a signed, `HttpOnly` cookie; signing in uses a state, PKCE and a nonce. Signing in only reads: pipelines still record with keys and tokens, below, and `/api/record` takes no session.

Without `--login-config`, reading is open: put it behind what guards your other internal tools (an identity-aware proxy, oauth2-proxy, your ingress' authentication).

## Who may record

Writing is guarded by the UI: a pipeline sends `Authorization: Bearer` with an API key or its CI's OIDC token. Each record keeps who wrote it, `key:<name>` or `<issuer>:<repository>`.

### API keys

`--keys-dir` is a directory with one file per key: the file's name is the key's name, its content the key. That is how a Kubernetes Secret mounts, so keep the keys in your secret store and sync them to a Secret (External Secrets, for example):

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: waas-ui-keys
stringData:
  acme-deliveries: <a long random key>
  gitlab-acme: <another>
```

The directory is read again every 10 seconds, so keys change without a restart:

- **Add** a key: a new entry. Hand it to the pipelines as `WAAS_API_KEY`.
- **Rotate**: add the new key, change `WAAS_API_KEY`, then remove the old one.
- **Revoke**: remove the entry.

A key can only record deliveries.

### OIDC tokens

With OIDC there is no key to keep: GitHub Actions and GitLab give each job a signed token naming its repository, and the UI checks it against the issuer's published keys. `--oidc-config` lists the issuers trusted, and which of their tokens:

```yaml
issuers:
  - name: github
    url: https://token.actions.githubusercontent.com
    audience: waas-ui
    claims:
      repository_owner: [acme]
  - name: gitlab
    url: https://gitlab.example.com
    audience: waas-ui
    claims:
      namespace_path: [acme, acme/platform]
```

- `audience` is the `aud` the token must carry; `waas deliver` asks for `waas-ui` unless `WAAS_API_AUDIENCE` says otherwise.
- `claims` is required: each claim listed must have one of its values. Without it, any repository on the issuer could record.
- `identity` names the claim that says who wrote a record; by default `repository` (GitHub), then `project_path` (GitLab), then `sub`.

On the pipeline's side:

- **GitHub Actions:** nothing to do; WaaS's workflow already has `id-token: write`. Leave `WAAS_API_KEY` unset and the token is sent.
- **GitLab:** the delivery jobs declare `WAAS_API_ID_TOKEN` with `aud: $WAAS_API_AUDIENCE` (`waas-ui`); leave `WAAS_API_KEY` unset.
- **Anywhere else:** set `WAAS_API_ID_TOKEN` to a token your CI issues, or use a key.

A key, when set, is sent instead of a token.

## The API

| | |
| --- | --- |
| `POST /api/record` | Records a delivery, as `waas deliver` sends it. `environment`, `service` and `status` (`success`, `failure` or `cancelled`) are required. Write-only: the one path pipelines need, so it can skip the guard in front of reading (see the chart's `ingress.record`) |
| `GET /api/deliveries` | Deliveries, newest first. `environment`, `service`, `status`, `since` (`24h`, `7d`, `30d` by default, or `all`), `limit` (500 by default) and `offset` (how many of the newest to skip: a page's start) |
| `GET /api/summary` | Counts, success rate, average duration, deliveries per day and per service, for the same filters |
| `GET /api/current` | Each environment's latest successful delivery of each service |
| `GET /api/me` | Who reads: `{"login": false}` without sign-in; the user, or a 401 with the providers to sign in with |

With sign-in, the `GET` paths but `/api/me` answer `401 {"error": "sign in to read", "login": true}` without a session.
