# API contract

All routes live under `/api/v1` and speak JSON. Bodies are the structs in `internal/model`, unchanged.

## Auth

The client sends `Authorization: Bearer <token>` on every route except login, the link callback, and the sync trigger. The agent routes take an agent key in place of a session token.

| Method | Path | Body | Returns |
|---|---|---|---|
| POST | `/auth/login` | `{"email","password"}` | `{"token","expiresAt","user": User}` |
| POST | `/auth/login`, after 10 wrong passwords in 15 minutes | same | 429 |
| POST | `/auth/logout` | none | 204 |
| GET | `/me` | none | `User` |

## Patients

A patient sees only their own ID. A clinician sees every patient. Every read writes an `Audit` row. An overlay covers up to 400 days.

| Method | Path | Returns |
|---|---|---|
| GET | `/patients` | `[]PatientSummary` |
| GET | `/patients/{id}` | `PatientSummary` |
| GET | `/patients/{id}/overlay?from=YYYY-MM-DD&to=YYYY-MM-DD` | `Overlay`, with `to` exclusive |
| POST | `/patients/{id}/sync` | `PatientSummary` after a sync. A failed link shows `status: "broken"` and a readable `error`. |

## Links

| Method | Path | Body | Returns |
|---|---|---|---|
| POST | `/patients/{id}/links/{source}` | `{"consent": true}` | `{"url"}` to open in the same browser. Only the patient can link. A `link_state` cookie ties the sign-in to it for 15 minutes. |
| GET | `/links/{source}/callback?code=&state=` | none | Redirect to `/?linked={source}` |
| DELETE | `/patients/{id}/links/{source}` | none | 204. Permanently deletes everything stored from the source: readings, doses, notes, insulin picks, and raw files. It also revokes the agent key. Only the patient can unlink. |
| POST | `/patients/{id}/uploads/{source}` | The exported file, up to 20 MB | `PatientSummary`. The link reads `uploaded` unless it already syncs. |

## Agents

An agent runs on a patient's computer and sends one source's files and dose notes. Its key opens the two `/agent` routes and nothing else.

| Method | Path | Body | Returns |
|---|---|---|---|
| POST | `/patients/{id}/agents/{source}` | none | `NewAgentKey`. `key` is shown once, and it replaces any earlier key. Only the patient can make one. |
| DELETE | `/patients/{id}/agents/{source}` | none | 204. Unlinking the source also revokes the key. |
| POST | `/agent/uploads?from=YYYY-MM-DD&to=YYYY-MM-DD` | The source's file, up to 20 MB | 204. The file replaces everything stored in the span, with `to` exclusive. |
| POST | `/agent/notes` | `[]DoseNote` | 204. Each note replaces the earlier one on the same dose, and an empty note clears it. Up to 500 at a time. |

`PatientSummary.agents` lists each agent's `source`, `createdAt`, and `lastUsedAt`.

## Insulin

| Method | Path | Body | Returns |
|---|---|---|---|
| GET | `/insulins` | none | `[]Insulin`, every insulin the app can name |
| PUT | `/patients/{id}/pen` | `{"insulin"}` | 204. The insulin the patient's pen holds. An empty name clears it. |
| PUT | `/patients/{id}/doses/insulin` | `{"source","t","units","insulin"}` | 204. The insulin of one dose. An empty name clears the pick. |

- `internal/insulin/catalog.go` holds the list. A name is matched in full, by its first three letters or more, or with a small misspelling. Text that could mean two insulins matches none.
- `Dose.insulin` is worked out on each read. `insulinFrom` is `choice`, `source`, `note`, or `pen`, in that order of priority, or empty when the insulin is unknown.
- Doses from two sources with the same units within 2 minutes count as one dose.
- `Overlay.stats` sums up the span. In `response`, `alone` covers doses with no carbs and no other dose from 4 hours before to the measured hour. `mixed` covers the rest.

## Sources

`GET /sources` returns `[]SourceInfo`, sorted by name. `linkable` means the app holds an OAuth client for the source. `files` describes the exported file it reads: `accept` is the extension, or empty for none, `hint` tells the patient which file, and `agent` means their computer can send it. `sandbox` means the provider made the data up for testing.

Unset times on a link (`consentAt`, `lastSyncAt`, `dataThrough`) are left out of the JSON.

## Sync trigger

`POST /sync` with header `X-Sync-Secret: <SYNC_SECRET>` starts a sync of every syncing link and answers 202 at once. The sync runs in the background and logs `sync: done` when it ends. A trigger while a sync runs starts nothing new.

## Errors

Every error is `{"error": "message"}` with a matching HTTP status.
