# Afterdose

Afterdose overlays Dexcom G7 glucose and smart-pen insulin doses on one chart per patient, so a patient and their clinician can see how blood sugar responds to each dose and each insulin.

This is a personal project for looking back at past data. It is not a medical device, it gives no dosing advice, and it is not affiliated with Dexcom, Medtronic, or any pen maker.

- One Go binary serves a JSON API under `/api/v1` and the React client.
- A nightly sync pulls each linked source with the patient's consent.
- It names the insulin in each dose, and sums up time in range and the glucose change after each insulin. It raises no alerts.

## Architecture

```
Dexcom API ─┐
            ├─► Source.Pull ─► model.Batch ─► store.SaveBatch ─► SQLite or Postgres
CareLink ───┤                                                          │
Pen files ──┘                                                          ▼
chart ◄─ generated TS types (web/src/model.ts) ◄─ JSON /api/v1 ◄─ store.Overlay
```

| Part | Path |
|---|---|
| Server | `cmd/overlay` |
| Patient's agent | `cmd/agent` |
| Shared structs (table, API body, TS type) | `internal/model` |
| Sources | `internal/source/dexcom`, `internal/source/carelink`, `internal/source/pens` |
| Database | `internal/store` (GORM) |
| Settings | `internal/config` |
| Web client | `web/`, built into `web/dist` and embedded in the binary |
| API contract | [docs/api.md](docs/api.md) |

The server binary has five subcommands.

| Command | Does |
|---|---|
| `overlay serve` | Runs the API and web client on `ADDR` |
| `overlay sync` | Pulls every linked source once |
| `overlay adduser EMAIL NAME patient\|clinician` | Adds a user. The password comes from `OVERLAY_PASSWORD`, or you type it |
| `overlay passwd EMAIL` | Changes a password and signs that user out everywhere |
| `overlay deluser EMAIL` | Deletes a user and all their data for good |

## Set up your own copy

Each copy uses its owner's own Dexcom app and its own database. Nothing in this repository signs in for you.

You need Go 1.26.12 or later and a current Node LTS.

1. Clone the repository and build the page.

   ```sh
   git clone https://github.com/cmagorian/afterdose.git
   cd afterdose
   (cd web && npm ci && npm run build)
   ```

2. Make a settings file with fresh keys. Keep a safe copy of `SECRET_KEY`, because stored sign-ins and notes cannot be read without it.

   ```sh
   (umask 077; sed -e "s|^SECRET_KEY=.*|SECRET_KEY=$(openssl rand -base64 32)|" -e "s|^SYNC_SECRET=.*|SYNC_SECRET=$(openssl rand -base64 32)|" .env.example > .env)
   ```

3. Make a Dexcom app and put its client ID and secret in `.env`. See [Dexcom developer app](#dexcom-developer-app). You can skip this step and add doses first.
4. Add yourself as a patient. Type a password of 12 characters or more when it waits.

   ```sh
   set -a; . ./.env; set +a
   go run ./cmd/overlay adduser you@example.com "Your Name" patient
   ```

5. Start the app, open http://localhost:8080, and sign in.

   ```sh
   go run ./cmd/overlay serve
   ```

6. Open **Manage** on your page. Link Dexcom, then add doses from your pen as the next section says.
7. Add your clinician with the role `clinician`. A clinician sees every patient on the copy, so run one copy per clinic.

- The default database is `sqlite:overlay.db` in the working directory. Back it up along with `SECRET_KEY`.
- For Postgres, set `DATABASE_URL=postgres://...` or run `docker compose up --build`.
- For the web client with hot reload, run `npm run dev` in `web/`.
- Every setting is listed in [.env.example](.env.example).
- Ten wrong passwords lock an email for 15 minutes. Limit requests per address at your proxy too, if the internet can reach your copy.
- Use HTTPS for any copy that other computers can reach. See [docs/deploy.md](docs/deploy.md).

## Pens

| Pen | How its doses get in |
|---|---|
| InPen, MiniMed Go | `glucose-agent` on your computer, or a CareLink CSV. See [CareLink status](#carelink-status). |
| NovoPen 6, NovoPen Echo Plus | Scan the pen with [xDrip+](https://github.com/NightscoutFoundation/xDrip) on Android, sync it to Nightscout, and upload `treatments.json` |
| A pen whose app writes to Apple Health or Tidepool | Upload a JSON export from Tidepool |
| Any other pen | Upload a pen log |

- **Nightscout:** open `https://YOUR-SITE/api/v1/treatments.json?count=5000` while signed in and save the page.
- **Tidepool:** choose Export Data, then JSON.
- **Pen log:** a CSV with `Time` and `Units` columns. `Insulin`, `Carbs`, and `Note` are optional.

  ```csv
  Time,Units,Insulin,Carbs,Note
  2026-01-31 08:30,4.5,Fiasp,40,breakfast
  2026-01-31 21:00,18,Tresiba,,
  ```

- The app keeps the doses and their notes from these three files and drops the rest.
- An upload replaces that source's doses on the days the file covers.
- A dose stamped in UTC with no local offset stops the upload, because the app cannot tell the patient's hour.
- Two sources can carry the same pen. The same units within 2 minutes count as one dose.
- A pen's priming shots show as doses unless its app removes them. In xDrip+, turn on "Remove priming doses".
- The readers follow the published Nightscout, xDrip+, and Tidepool formats and are tested on made-up files. Check one day against your pen's own app before you rely on it.

## Tests

The repository keeps end-to-end tests only, in `e2e/`.

| Test | What it runs | Command |
|---|---|---|
| `TestLocal` | Builds the binary and runs it against fake Dexcom and CareLink servers. Walks sign-in, consent, linking, sync, the overlay, pen files, access control, and unlinking. | `go test ./e2e` |
| `TestDeployed` | Runs the access and overlay checks against a running instance with two sub-accounts. Skips when `E2E_BASE_URL` is unset. | `set -a; . ./.env.e2e; set +a; go test -run TestDeployed ./e2e` |

- Build the web client first (`cd web && npm run build`). `TestLocal` checks that `/` serves it.
- Neither test calls a real Dexcom or Medtronic host.
- Set up the sub-accounts for `TestDeployed` once per instance:
  1. Copy `.env.e2e.example` to `.env.e2e` and fill it in. Git ignores `.env.e2e`.
  2. On the instance, add both accounts with `overlay adduser`, using the passwords from `.env.e2e`.

### On a Kubernetes cluster

`deploy/helm/e2e.sh` runs `TestDeployed` against a throwaway install on the current `kubectl` context.

1. Builds the image and pushes it, tagged with the commit (`-dirty` for uncommitted changes).
2. Installs `deploy/helm/afterdose` into a new `afterdose-e2e-<timestamp>` namespace, with fresh sub-account passwords.
3. Port-forwards the Service and runs `TestDeployed`.
4. Uninstalls and deletes the namespace, pass or fail.

The run turns persistence off, so SQLite lives in an `emptyDir` and no volume outlives it. The pushed image tag is the only thing left behind.

| Variable | Default | Purpose |
|---|---|---|
| `PUSH_REPO` | none, required | Where this machine pushes |
| `PULL_REPO` | `PUSH_REPO` | Where the cluster pulls |
| `BUILDER` | the current builder | `docker buildx` builder |
| `PULL_SECRET` | none | `NAMESPACE/NAME` of a pull secret to copy into the test namespace |
| `PLATFORM` | `linux/amd64` | Node platform |
| `KEEP` | unset | `1` leaves the namespace up for inspection |

Any registry works. Sign in with `docker login` first. Keep your settings in `deploy/helm/registry.local.env`, which git ignores.

```sh
PUSH_REPO=ghcr.io/cmagorian/afterdose PULL_SECRET=default/ghcr-pull ./deploy/helm/e2e.sh
```

## Nightly sync

Any scheduler can trigger the sync.

```sh
curl -X POST -H "X-Sync-Secret: $SYNC_SECRET" "$BASE_URL/api/v1/sync"
```

The repo ships two schedulers. Use one.

- GitHub Actions in `.github/workflows/nightly-sync.yml`
- A Cloudflare Worker Cron Trigger in `deploy/cloudflare-cron/`

`overlay sync` does the same work from a shell or system cron.

## Dexcom developer app

1. Create an account at https://developer.dexcom.com and add an app under My Apps.
2. Set the redirect URI to `BASE_URL/api/v1/links/dexcom/callback`. Dexcom requires an exact match, so register one URI per environment, such as `http://localhost:8080/api/v1/links/dexcom/callback` for local testing.
3. Copy the client ID and secret into `DEXCOM_CLIENT_ID` and `DEXCOM_CLIENT_SECRET`.
4. Test against the sandbox first. Sandbox sign-in offers a list of fake users and takes no password.
5. Apply for Limited Access to use real accounts. It allows up to 5 authorized users.
6. A public release needs Full Access. See [docs/hosted-version.md](docs/hosted-version.md).

| Setting | Sandbox | Production (US) |
|---|---|---|
| `DEXCOM_AUTH_URL` | `https://sandbox-api.dexcom.com/v3/oauth2/login` | `https://api.dexcom.com/v3/oauth2/login` |
| `DEXCOM_TOKEN_URL` | `https://sandbox-api.dexcom.com/v3/oauth2/token` | `https://api.dexcom.com/v3/oauth2/token` |
| `DEXCOM_API_URL` | `https://sandbox-api.dexcom.com` | `https://api.dexcom.com` |
| `DEXCOM_SCOPES` | `offline_access` | `offline_access` |

- OAuth paths use `/v3/oauth2/...`, per Dexcom's authentication docs (checked 2026-12-12). Older third-party code uses `/v2/oauth2/...`.
- Patients outside the US use `https://api.dexcom.eu` or `https://api.dexcom.jp`.

Sources, checked 2026-12-12:

- https://developer.dexcom.com/docs/dexcom/authentication
- https://developer.dexcom.com/docs/dexcomv3/endpoint-overview
- https://developer.dexcom.com/docs/dexcom/scopes-access

## CareLink status

> **The server cannot sync CareLink. The patient's computer sends the doses, or the patient uploads a CSV export.**

- MiniMed publishes no developer program. No `CARELINK_*` OAuth client ID, secret, or endpoint is available to the server.
- `glucose-agent` uses the private interface of the CareLink Connect phone app. Medtronic can change or block it at any time.
- The patient page has an "Upload export" button for a CSV downloaded from CareLink. The doses in it replace what was stored for the days the file covers, so uploading the same file twice keeps one copy.
- "Unlink" is for the patient alone. It permanently deletes everything stored from that source, along with its sign-in and the agent's key. Database backups keep their own copy.
- The Link button shows only for a source with an OAuth client. With every `CARELINK_*` variable blank, CareLink offers upload alone.
- The OAuth sync flow and the parser are implemented, and `TestLocal` runs both against a fake CareLink server.

### Send doses from your computer

`glucose-agent` pulls your CareLink report and the notes on your recent doses, and sends them to the overlay. Your CareLink sign-in stays on your computer.

1. Build the agent.

   ```sh
   mkdir -p ~/.local/bin && go build -o ~/.local/bin/glucose-agent ./cmd/agent
   ```

2. On your patient page, choose "Connect this computer". Run the `connect` command it shows and paste the key.
3. Sign in to CareLink with the login script from [carelink-python-client](https://github.com/ondrej1024/carelink-python-client). It needs Firefox and writes `logindata.json`.
4. Hand the sign-in to the agent, then delete `logindata.json`.

   ```sh
   ~/.local/bin/glucose-agent signin PATH/TO/logindata.json
   ```

5. Send the last 14 days. `-days 90` reaches further back.

   ```sh
   ~/.local/bin/glucose-agent run
   ```

6. On a Mac, run it every four hours and at login. CareLink keeps dose notes for about a day, so a longer gap can lose some. `unschedule` turns it off.

   ```sh
   ~/.local/bin/glucose-agent schedule
   ```

- The agent keeps its key and CareLink sign-in in plain text in `~/Library/Application Support/glucose-agent/state.json`, readable only by your user account. Scheduled runs log to `agent.log` beside it.
- Each run renews the CareLink sign-in. The community project reports that it lapses after about a week without a run. Then repeat steps 3 and 4.
- The patient page shows when the computer last sent data, and warns after two days without any.
- "Disconnect computer" revokes the key at once.

## Deployment

- Hosting options and a recommended free path are in [docs/deploy.md](docs/deploy.md).
- Kubernetes with Helm is below.
- Requirements for a public, paid version are in [docs/hosted-version.md](docs/hosted-version.md).

### Kubernetes with Helm

`deploy/helm/deploy.sh` deploys the current commit to the current `kubectl` context. The `deploy` skill in `.claude/skills/deploy/` walks an agent through it.

1. Refuses to run with uncommitted changes.
2. Builds and pushes the image, tagged with the commit. Registry settings are the same as for the cluster e2e run.
3. Runs `helm upgrade --install` into the `afterdose` namespace and waits for the rollout.
4. Checks that `/` answers, then prints the revision and the rollback command.

| Resource | Notes |
|---|---|
| Deployment | One replica, `Recreate`, because SQLite has one writer |
| PVC `overlay-data` | The cluster's default storage class, 1Gi. Kept on uninstall. |
| Secret `overlay` | `SECRET_KEY` and `SYNC_SECRET`, generated once and reused on upgrade. Kept on uninstall. |
| CronJob `overlay-sync` | Calls `/api/v1/sync` inside the cluster at 10:17 UTC |
| Ingress | Traefik `websecure`, only when `ingress.host` is set |
| Secret `overlay-sources` | Dexcom client ID and secret. You create it. Optional. |

- Hostname, `BASE_URL`, and storage go in `deploy/helm/values.local.yaml`, which git ignores. Start from `values.local.example.yaml`.
- Add users with `kubectl exec -i ... /overlay adduser`, passing the password on stdin. The skill has the exact commands for users, the TLS secret, and Dexcom credentials.
- Roll back with `helm rollback overlay -n afterdose`. A rollback never restores data.


## License

[MIT](LICENSE)
