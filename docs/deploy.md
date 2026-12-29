# Deploying

Prices and limits below were checked on 2026-12-12 against the cited pages. Items marked "unverified" were not confirmed on a provider page. Recheck before you rely on any number.

## What the app needs

- One long-running process: `overlay serve` on port 8080.
- A database: SQLite on a persistent disk, or Postgres.
- A public HTTPS URL, used as `BASE_URL` and in the Dexcom redirect URI.
- One HTTP POST a night to `/api/v1/sync`, from an outside scheduler.

## Recommended default: Fly.io with SQLite on a volume

One machine, one volume, no second provider. The machine stops when idle and the scheduler's POST starts it again.

### Cost

| Item | Price | Source |
|---|---|---|
| Plan | Every new account starts on the Free plan. $1 credit without a card, $5 of monthly usage once a card is added, up to 3 Machines | [Fly pricing][fly-pricing] |
| shared-cpu-1x, 256 MB | $2.19/month if it runs all month, billed per second while running | [Fly pricing][fly-pricing] |
| Volume | $0.15 per GB per month, provisioned | [Fly pricing][fly-pricing] |
| Snapshots | Daily by default, kept 5 days. $0.08 per GB per month after the first 10 GB, billed since 2026-01-01 | [Fly pricing][fly-pricing], [Fly snapshot notice][fly-snap] (via search summary) |

A 256 MB machine plus a 1 GB volume comes to at most $2.34 a month, inside the $5 allowance.

### Steps

1. Install `flyctl` and run `fly auth login`.
2. Pick an app name. The public URL becomes `https://APP.fly.dev`.
3. Save this as `fly.toml` in the repo root.

   ```toml
   app = "APP"
   primary_region = "iad"

   [env]
     BASE_URL = "https://APP.fly.dev"
     DATABASE_URL = "sqlite:/data/overlay.db"

   [http_service]
     internal_port = 8080
     force_https = true
     auto_stop_machines = "stop"
     auto_start_machines = true
     min_machines_running = 0

   [mounts]
     source = "overlay_data"
     destination = "/data"

   [[vm]]
     size = "shared-cpu-1x"
     memory = "256mb"
   ```

4. Create the app and the volume.

   ```sh
   fly apps create APP
   fly volumes create overlay_data --size 1 --region iad
   ```

5. Set secrets. Generate each secret with `openssl rand -base64 32`.

   ```sh
   fly secrets set \
     SECRET_KEY=... \
     SYNC_SECRET=... \
     DEXCOM_CLIENT_ID=... \
     DEXCOM_CLIENT_SECRET=... \
     DEXCOM_AUTH_URL=https://sandbox-api.dexcom.com/v3/oauth2/login \
     DEXCOM_TOKEN_URL=https://sandbox-api.dexcom.com/v3/oauth2/token \
     DEXCOM_API_URL=https://sandbox-api.dexcom.com \
     DEXCOM_SCOPES=offline_access
   ```

6. Deploy with `fly deploy`. Fly builds the repo `Dockerfile`.
7. Add the first user. Fly secrets are visible in SSH sessions ([Fly Rails config guide][fly-env]). SSH defaults to root, so connect as the image's user to keep the SQLite files owned by it.

   ```sh
   fly secrets set OVERLAY_PASSWORD='at-least-12-characters'
   fly ssh console --user nonroot -C '/overlay adduser jane@example.com "Jane Doe" clinician'
   fly secrets unset OVERLAY_PASSWORD
   ```

8. Add the redirect URI in the Dexcom app (next section).
9. Set up one scheduler (below).

### Notes

- Fly mounts a volume owned by the image's user. The image runs as uid 65532 and pre-creates `/data` with that owner. This comes from Fly community threads, not Fly docs, so check with `fly ssh console -C 'ls -ld /data'` after the first deploy. Unverified.
- A volume attaches to one machine. Do not scale past one machine on SQLite.
- Snapshots are a safety net. Fly advises against using them as the only backup.

## Dexcom redirect URI

- Dexcom requires the redirect URI to match exactly ([Dexcom auth][dx-auth]).
- Register `https://YOUR_HOST/api/v1/links/dexcom/callback`, where `YOUR_HOST` matches `BASE_URL`.
- Whether one Dexcom app accepts several redirect URIs is unverified. If it accepts one, keep a separate Dexcom app for local development.
- Switch the three `DEXCOM_*_URL` values from `sandbox-api.dexcom.com` to `api.dexcom.com` once Limited Access is granted.

## Scheduler

Use one. Both POST `/api/v1/sync` with `X-Sync-Secret`, and both run in UTC.

| | GitHub Actions | Cloudflare Worker Cron |
|---|---|---|
| File | `.github/workflows/nightly-sync.yml` | `deploy/cloudflare-cron/` |
| Secrets | Repo secrets `OVERLAY_URL`, `SYNC_SECRET` | `wrangler secret put SYNC_SECRET`; `OVERLAY_URL` in `wrangler.toml` |
| Run time limit | None needed. The trigger answers 202 at once and the sync runs on the server. | Same |
| Free plan | Scheduled runs may be delayed under load. In public repos they stop after 60 days without repo activity ([GitHub schedule docs][gh-schedule]) | 5 Cron Triggers per account on Workers Free ([Workers limits][cf-limits]) |

GitHub Actions setup:

1. Set the repo variable `NIGHTLY_SYNC` to `on`, and add repo secrets `OVERLAY_URL` (for example `https://APP.fly.dev`) and `SYNC_SECRET`.
2. Run the workflow once by hand from the Actions tab to test it.

Cloudflare Worker setup:

```sh
cd deploy/cloudflare-cron
# edit OVERLAY_URL in wrangler.toml
npx wrangler secret put SYNC_SECRET
npx wrangler deploy
```

A sleeping host must wake on the POST. Fly, Render, and Cloud Run all start an instance on an incoming request. The GitHub workflow retries 3 times, 30 seconds apart. The sync must finish inside the HTTP request, so the host's request timeout must cover a full sync.

## Other options

| Option | Free? | Database | Sleeps? | Fit |
|---|---|---|---|---|
| Cloudflare Tunnel + your own always-on machine | Tunnel is free; you pay for the machine | SQLite on local disk | No | Good if you already run a home server or VPS |
| Cloudflare Containers | No. Needs Workers Paid, $5/month | Postgres elsewhere; disk is wiped when the container sleeps | Yes | Workable but more moving parts |
| Google Cloud Run + Neon | Yes, within free tiers | Neon Postgres | Yes, scales to zero | Good fully free option |
| Render free + Neon | Yes | Neon Postgres; Render free Postgres expires after 30 days | Yes, after 15 min | Fine for a demo; about a 1-minute wake |
| Koyeb | No free compute instance listed | Free Postgres tier listed, details unclear | Unverified | Not recommended |

### Cloudflare Tunnel

- `cloudflared` opens an outbound-only connection, so the machine needs no open ports.
- Cloudflare announced the tunnel connector at no cost for any organization ([Cloudflare blog, 2021-04-15][cf-free]). Current Zero Trust plan terms were not rechecked. Unverified for 2026.
- Publishing a hostname needs a Cloudflare account and a domain on Cloudflare ([Tunnel get started][cf-tunnel]).
- Quick Tunnels (`trycloudflare.com`) need no account but are for testing only and cap at 200 in-flight requests ([Quick Tunnels][cf-quick]).
- Steps: run the binary or `docker run` on the machine, create a tunnel in the Cloudflare dashboard, route `overlay.yourdomain` to `http://localhost:8080`, run the `cloudflared` command the dashboard gives you, then set `BASE_URL=https://overlay.yourdomain`.
- The machine must stay on, and you own its backups and patching.

### Cloudflare Workers and Containers

- Workers run JavaScript or WebAssembly per request. They cannot host this Go server's process.
- Containers run on Workers Paid, $5/month, which includes 25 GiB-hours memory, 375 vCPU-minutes, and 200 GB-hours disk a month ([Containers pricing][cf-containers-price], [Containers overview][cf-containers]).
- Container disk is ephemeral. A sleeping container restarts with a fresh disk from the image ([Containers architecture][cf-containers-arch]). SQLite would lose data, so use Neon or Supabase.

### Google Cloud Run

- Free tier per month is 2 million requests, 180,000 vCPU-seconds, and 360,000 GB-seconds of memory, under request-based billing ([Google Cloud free features][gcp-free]). Free-tier region limits are unverified.
- Request timeout defaults to 5 minutes and can rise to 60 ([Cloud Run request timeout][gcp-timeout]). Set `--timeout=900` so a full sync fits.
- Instances are replaced freely. Cloud Storage FUSE mounts lack file locking ([Cloud Storage volume mounts][gcp-fuse]), so do not put SQLite there. Use Neon.
- A Google Cloud billing account is required. Unverified whether a card is charged at $0 usage.

### Render

- Free web services spin down after 15 minutes without traffic and take about a minute to wake. 750 free instance hours per workspace per month. No persistent disk on free ([Render free][render-free]).
- Free Render Postgres expires 30 days after creation, with a 14-day grace period ([Render free][render-free]). Use Neon instead.

### Koyeb

- The pricing page lists no free compute instance. It lists a free Postgres tier with 0.25 vCPU, 1 GB RAM, and 1 GB storage, labeled "Free 5h" without explanation ([Koyeb pricing][koyeb]).

## Database

| Provider | Free plan | Source |
|---|---|---|
| Neon | 1 GB storage per project, 100 CU-hours per project, 100 projects. Always scales to zero after 5 minutes idle | [Neon pricing][neon] |
| Supabase | 500 MB per project, 2 active projects. Paused after 1 week of inactivity | [Supabase pricing][supabase] |

- Neon fits a nightly job. The sync wakes it, and it suspends again after 5 minutes.
- A nightly sync should count as activity for Supabase's 1-week pause, but this is unverified.
- Set `DATABASE_URL=postgres://USER:PASS@HOST/DB?sslmode=require`.

SQLite on a persistent volume is fine when all of these hold:

- one instance only
- a disk that survives restarts and sleep
- a pilot-sized load (5 patients, one clinician)
- a backup you have tested restoring

Use Postgres when the host has an ephemeral disk, scales to zero by replacing instances, or runs more than one instance.

## Environment variables

Set these on any host. Every variable is described in [.env.example](../.env.example).

| Variable | Value in production |
|---|---|
| `BASE_URL` | Public HTTPS URL, no trailing slash |
| `DATABASE_URL` | `sqlite:/data/overlay.db` or `postgres://...` |
| `SECRET_KEY` | `openssl rand -base64 32`. Losing it makes stored tokens unreadable |
| `SYNC_SECRET` | `openssl rand -base64 32`, same value in the scheduler |
| `DEXCOM_CLIENT_ID`, `DEXCOM_CLIENT_SECRET` | From the Dexcom app |
| `DEXCOM_AUTH_URL`, `DEXCOM_TOKEN_URL`, `DEXCOM_API_URL` | Sandbox or production values from the README |
| `DEXCOM_SCOPES` | `offline_access` |
| `CARELINK_*` | Blank. See README "CareLink status" |
| `ADDR`, `SYNC_OVERLAP`, `SYNC_BACKFILL` | Defaults are fine |

## Sources

All checked 2026-12-12.

- Fly pricing: https://docs.fly.io/about/pricing
- Fly snapshot billing notice: https://community.fly.io/t/we-are-going-to-start-charging-for-volume-snapshots-from-january-2026/26202
- Fly environment configuration: https://docs.fly.io/rails/the-basics/configuration
- Fly config reference: https://docs.fly.io/reference/configuration/
- Fly SSH console: https://docs.fly.io/flyctl/ssh-console
- Dexcom authentication: https://developer.dexcom.com/docs/dexcom/authentication
- Cloudflare blog, Tunnel for everyone (2021-04-15): https://blog.cloudflare.com/tunnel-for-everyone
- Cloudflare Tunnel get started: https://developers.cloudflare.com/tunnel/get-started/
- Cloudflare Quick Tunnels: https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/do-more-with-tunnels/trycloudflare/
- Cloudflare Containers overview: https://developers.cloudflare.com/containers/
- Cloudflare Containers pricing: https://developers.cloudflare.com/containers/pricing/
- Cloudflare Containers architecture: https://developers.cloudflare.com/containers/platform-details/architecture/
- Cloudflare Workers limits: https://developers.cloudflare.com/workers/platform/limits/
- Cron Triggers: https://developers.cloudflare.com/workers/configuration/cron-triggers/
- GitHub Actions schedule event: https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#schedule
- Google Cloud free features: https://docs.cloud.google.com/free/docs/free-cloud-features
- Cloud Run request timeout: https://docs.cloud.google.com/run/docs/configuring/request-timeout
- Cloud Run Cloud Storage volume mounts: https://docs.cloud.google.com/run/docs/configuring/services/cloud-storage-volume-mounts
- Render free instances: https://render.com/docs/free
- Koyeb pricing: https://www.koyeb.com/pricing
- Neon pricing: https://neon.com/pricing
- Supabase pricing: https://supabase.com/pricing

[fly-pricing]: https://docs.fly.io/about/pricing
[fly-snap]: https://community.fly.io/t/we-are-going-to-start-charging-for-volume-snapshots-from-january-2026/26202
[fly-env]: https://docs.fly.io/rails/the-basics/configuration
[dx-auth]: https://developer.dexcom.com/docs/dexcom/authentication
[cf-free]: https://blog.cloudflare.com/tunnel-for-everyone
[cf-tunnel]: https://developers.cloudflare.com/tunnel/get-started/
[cf-quick]: https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/do-more-with-tunnels/trycloudflare/
[cf-containers]: https://developers.cloudflare.com/containers/
[cf-containers-price]: https://developers.cloudflare.com/containers/pricing/
[cf-containers-arch]: https://developers.cloudflare.com/containers/platform-details/architecture/
[cf-limits]: https://developers.cloudflare.com/workers/platform/limits/
[gh-schedule]: https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#schedule
[gcp-free]: https://docs.cloud.google.com/free/docs/free-cloud-features
[gcp-timeout]: https://docs.cloud.google.com/run/docs/configuring/request-timeout
[gcp-fuse]: https://docs.cloud.google.com/run/docs/configuring/services/cloud-storage-volume-mounts
[render-free]: https://render.com/docs/free
[koyeb]: https://www.koyeb.com/pricing
[neon]: https://neon.com/pricing
[supabase]: https://supabase.com/pricing
