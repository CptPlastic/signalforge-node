# SignalForge Hub API

SignalForge Hub exposes one API per hub. The browser console, recorder clients, public players, and trusted peer hubs all talk to the same HTTP surface.

This document is the operator API guide. It is intentionally compact: use it to understand what can be automated, which endpoints are public, and which routes require an authenticated admin session.

## Base URL

Use the public hub URL as the base URL:

```text
https://p7hub.projectseven.us
```

API routes are under `/api/v1` unless noted. Public player and recorder ingest routes are intentionally outside the authenticated console API.

## Authentication

Console API authentication uses the same magic-link session cookie as the web UI. Native clients may also send the session token as `Authorization: Bearer <sessionToken>`.

- Public: health, version, update check, recorder ingest, public player routes.
- Authenticated user: call browsing, radio sets, talkgroup preferences, source visibility.
- Admin: users, audit logs, source management, hub identity, federation peers, directory refresh.

Source upload uses a source API key submitted as multipart form field `key` to `POST /api/call-upload`. Those upload keys are unchanged.

External alert watchers and Grok Voice workflows should use a **Call Log API key**. Send it as either:

```text
Authorization: Bearer sf_log_...
X-API-Key: sf_log_...
```

Call Log keys are read-only. They can list/search calls, poll new traffic, and fetch audio. They cannot manage users, sources, radio sets, or other console write APIs. Session cookies and mobile Bearer session tokens continue to work exactly as before.

## Call Log API Keys

Authenticated session required. Guests cannot create keys.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/call-log/keys` | List the signed-in user's Call Log keys. Secrets are never returned. |
| `POST` | `/api/v1/call-log/keys` | Create a key. The plaintext `apiKey` is returned once. |
| `DELETE` | `/api/v1/call-log/keys/{id}` | Revoke a key. |

Create body:

```json
{
  "label": "Grok Voice alerts",
  "sourceIds": ["sdr-okc"],
  "radioSetIds": ["rs_abc123"]
}
```

`sourceIds` and `radioSetIds` are optional. Empty means every call the owning user can already hear. A scoped key can only read the listed sources and/or radio sets, and still cannot exceed that user's normal permissions.

Keys are stored as SHA-256 hashes. The console shows only a prefix such as `sf_log_a1b2c3d4`.

Example:

```bash
curl -X POST https://p7hub.projectseven.us/api/v1/call-log/keys \
  -H 'Content-Type: application/json' \
  -H "Cookie: p7_session=$SESSION" \
  -d '{"label":"Grok Voice alerts"}'
```

## Public System Endpoints

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/health` | Basic hub health. |
| `GET` | `/api/v1/version` | Server build/version metadata. |
| `GET` | `/api/v1/update-check` | Current deployment versus public image manifest. |

Example:

```bash
curl https://p7hub.projectseven.us/api/v1/health
```

## Auth Endpoints

| Method | Path | Purpose |
| --- | --- | --- |
| `POST` | `/api/v1/auth/magic-link` | Request a login token for an email address. |
| `GET` | `/api/v1/auth/verify?token=...` | Verify a magic-link token and create a session cookie. |
| `POST` | `/api/v1/auth/logout` | Revoke the current session. |
| `GET` | `/api/v1/auth/me` | Return current session/user state. |
| `DELETE` | `/api/v1/auth/me` | Permanently delete the signed-in account and revoke the session (required for App Store account-deletion guidelines). |

## Hub Identity And Directory

Admin session required unless noted.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/hub/identity` | Read local hub identity. Requires any authenticated user. |
| `PUT` | `/api/v1/hub/identity` | Update name, public URL, region, contact, and federation toggle. |
| `POST` | `/api/v1/hub/identity/keypair` | Generate the local Ed25519 hub keypair if missing. Returns only the public key. |
| `POST` | `/api/v1/hub/directory/refresh` | Fetch the configured public directory feed and update local trust fields. |
| `GET` | `/api/v1/hub/federation/status` | Admin status view for identity, trust, peer pull health, shared sources, and imports. |

The hub private key is stored locally and is never returned by API responses.

## Federation Peers

Admin session required.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/hub/invites` | List active/recent hub invites. |
| `POST` | `/api/v1/hub/invites` | Create a peer invite token. |
| `POST` | `/api/v1/hub/invites/accept` | Accept a remote invite. Used by peer hubs. |
| `DELETE` | `/api/v1/hub/invites/{id}` | Revoke an invite. |
| `GET` | `/api/v1/hub/peers` | List known peer hubs. |
| `POST` | `/api/v1/hub/peers` | Connect to a remote hub with its URL and invite token. |
| `PATCH` | `/api/v1/hub/peers/{id}/enable` | Re-enable a disabled peer. |
| `DELETE` | `/api/v1/hub/peers/{id}` | Remove a peer and imported calls/sources from that peer. |

## Federation Pull API

These routes are read by peer hubs. Remote hubs send `X-SignalHub-Peer-ID` so the serving hub can label the peer request.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/federation/sources` | List exportable shared local sources. |
| `GET` | `/api/v1/federation/calls?since=0&limit=100` | Pull exportable calls newer than `since` (live incremental sync). |
| `GET` | `/api/v1/federation/calls?recent=1&limit=100` | Pull the newest exportable calls (historical backfill). Optional `before=<callId>` pages older than that ID. |

Imported remote calls are readable locally but are not exported again.

## Calls

Authenticated session **or** Call Log API key required.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/calls` | List calls with pagination, search, talkgroup, group, source, and radio-set filters. |
| `GET` | `/api/v1/conversations` | Opt-in grouped call-log view. Adjacent same-system/talkgroup calls include chronological `parts` for continuous playback. |
| `GET` | `/api/v1/calls/{id}/audio` | Download/play call audio if readable by the current user or Call Log key. |
| `GET` | `/api/v1/call-log` | Alert-friendly call log with incremental ingest, search, and audio URLs. |
| `GET` | `/api/v1/call-log/{id}` | One call-log record, including `audioUrl`. |
| `GET` | `/api/v1/calls/groups` | List distinct talkgroup groups. |
| `GET` | `/api/v1/talkgroups/distinct` | List distinct talkgroups for radio-set editing. |
| `GET` | `/api/v1/talkgroups/settings` | List talkgroup preferences. |
| `PUT` | `/api/v1/talkgroups/{talkgroup}/settings` | Save favorite/muted settings. |
| `DELETE` | `/api/v1/talkgroups/{talkgroup}` | Delete local talkgroup settings. |

Common `/api/v1/calls`, `/api/v1/conversations`, and `/api/v1/call-log` query parameters:

| Parameter | Meaning |
| --- | --- |
| `limit` | Page size. |
| `offset` | Page offset. |
| `q` | Search text across talkgroup ID/label/group/tag, system, source, and transcript. |
| `talkgroups` | Comma-separated talkgroup IDs. |
| `group` | Talkgroup group substring. |
| `groups` | Comma-separated exact talkgroup groups. |
| `radioSetId` | Filter by saved radio set. |
| `sourceId` | Filter by source. |
| `from` / `to` | Inclusive time range as Unix seconds, `YYYY-MM-DD`, or RFC3339. |
| `hasTranscript` | `true` or `false`. |
| `system` / `systemLabel` | System label substring. |
| `frequency` | Exact frequency in Hz. |
| `minFrequency` / `maxFrequency` | Frequency range in Hz. |
| `minDuration` / `maxDuration` | Duration range in seconds. |
| `after_id` | Return calls with ID greater than this cursor. Forces `id` ascending order. |
| `sort` | Field such as `datetime`, `duration`, `talkgroup`, `frequency`, or `id`. |
| `order` | `asc` or `desc`. |

### Incremental ingest for alerts and voice workflows

`GET /api/v1/call-log` is the recommended poll endpoint. Pass `after_id` (use `0` on the first poll) and keep `nextAfterId` from the response. Ordering is deterministic by call ID, so a watcher can pull new traffic without missing or duplicating records.

```bash
# First poll
curl -H "Authorization: Bearer sf_log_REPLACE_ME" \
  "https://p7hub.projectseven.us/api/v1/call-log?after_id=0&limit=100"

# Later polls
curl -H "X-API-Key: sf_log_REPLACE_ME" \
  "https://p7hub.projectseven.us/api/v1/call-log?after_id=1124569&limit=100"
```

Example response:

```json
{
  "calls": [
    {
      "id": 1124570,
      "sourceId": "sdr-okc",
      "sourceLabel": "OKC SDR",
      "dateTime": 1781752255,
      "systemLabel": "OKWIN",
      "talkgroup": 3247,
      "talkgroupLabel": "OKC PD Santa Fe",
      "talkgroupGroup": "Oklahoma City",
      "frequency": 853175000,
      "duration": 1.4142,
      "transcriptText": "shots fired downtown",
      "transcriptStatus": "done",
      "audioUrl": "/api/v1/calls/1124570/audio"
    }
  ],
  "nextAfterId": 1124570,
  "hasMore": false,
  "limit": 100
}
```

Fetch audio with the same key:

```bash
curl -H "Authorization: Bearer sf_log_REPLACE_ME" \
  -o call-1124570.audio \
  "https://p7hub.projectseven.us/api/v1/calls/1124570/audio"
```

Keyword search across transcripts and metadata:

```bash
curl -H "Authorization: Bearer sf_log_REPLACE_ME" \
  "https://p7hub.projectseven.us/api/v1/call-log?q=shots%20fired&hasTranscript=true&from=1781750000&to=1781759999"
```

A lightweight poll loop is enough for alerting: search or watch talkgroups, then play `audioUrl` or tune a matching radio-set stream. Existing Discord/incident integrations remain incident-scoped and are unchanged.

`/api/v1/calls` still returns a bare array of transmissions for recorder, federation, mobile, and the web console. Session callers continue to see redacted placeholders for calls they cannot hear. Call Log API keys omit unreadable or out-of-scope calls instead of returning redacted rows.

`/api/v1/calls` remains backward compatible and returns individual transmissions for
existing recorder, federation, and mobile clients. `/api/v1/conversations`
uses the same filters and sort options, but combines calls when the next call
starts within `CONVERSATION_GAP_SECONDS` (default `4`) after the prior call
ends. It returns the first call's normal fields plus `endDateTime`,
`partCount`, and oldest-first `parts`. Each part remains downloadable through
the existing `/api/v1/calls/{id}/audio` endpoint.

Grouping is calculated when the endpoint is queried, not stored in the
database. No migration or historical backfill is needed, and changing the
environment value takes effect after the hub restarts.

The WebSocket/live-stream and `/api/v1/calls` surfaces continue to emit
individual calls for compatibility. SignalForge Mobile can adopt
`/api/v1/conversations` and play `parts` oldest-first when it is ready; no
mobile change is required for this server release.

## Call Storage And Retention (Admin)

Call audio is stored in Postgres (`BYTEA`). On busy hubs this grows quickly and can fill the database volume. Configure archival to export old calls to disk and remove them from the database.

Environment:

| Variable | Meaning |
| --- | --- |
| `CALL_ARCHIVE_DIR` | Host path for exported call files (mount a spacious volume here). |
| `CALL_RETENTION_DAYS` | When set with `CALL_ARCHIVE_DIR`, the hub auto-archives calls older than this many days every 6 hours. `0` disables the scheduler (manual API still works). |
| `CALL_ARCHIVE_S3_URI` | Optional `s3://space-name/prefix` destination (DigitalOcean Spaces or other S3-compatible store). |
| `CALL_ARCHIVE_S3CFG` | Path to the [s3cmd](https://docs.digitalocean.com/products/spaces/reference/s3cmd/) config file inside the api container (default `/etc/signalforge/s3cfg`). |
| `CALL_ARCHIVE_DELETE_LOCAL_AFTER_S3` | When `true`, remove local day folders after a successful `s3cmd sync`. |
| `CALL_ARCHIVE_VACUUM_FULL` | When `true` (default), run `VACUUM FULL` on `calls` after the last batch of a retention sweep finishes (`remainingOld=0`). Intermediate batches run `VACUUM ANALYZE` only. |
| `SPACES_ACCESS_KEY` / `SPACES_SECRET_KEY` / `SPACES_ENDPOINT` | Optional — api entrypoint writes `CALL_ARCHIVE_S3CFG` at start (e.g. `nyc3.digitaloceanspaces.com`). |

Archive layout:

```text
/data/call-archive/
  2026-06-01/
    call-12345.json
    call-12345.mp3
```

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/admin/calls/storage` | Call count, total audio bytes, oldest/newest call timestamps, retention config. |
| `GET` | `/api/v1/admin/calls/archive/status` | Background archive job progress (`running`, `phase`, counts, `statusLine`). |
| `POST` | `/api/v1/admin/calls/archive` | Export then delete calls older than N days. Default: **async** background sweep (returns immediately). |

Archive request body:

```json
{
  "olderThanDays": 30,
  "dryRun": true,
  "limit": 100,
  "async": true
}
```

`dryRun: true` reports how many calls and bytes would be freed without writing or deleting anything.

`async: true` (default for real runs) starts a background sweep on the server and returns job status immediately — avoids HTTP proxy timeouts. Poll `GET /api/v1/admin/calls/archive/status` every few seconds. Set `async: false` for a synchronous single sweep (requires long proxy timeouts).

`untilEmpty: true` (default for real runs) keeps batching until `remainingOld` is 0 or a 4-hour safety limit is hit. Set `untilEmpty: false` for a single batch only.

After large deletes, the hub vacuums the `calls` table automatically. `VACUUM FULL` (returning disk to the OS) runs when a retention sweep finishes; set `CALL_ARCHIVE_VACUUM_FULL=false` to skip the full shrink and rely on `VACUUM ANALYZE` only.

## Incident Retention

Closed and archived incidents are purged separately from call audio.

| Variable | Meaning |
| --- | --- |
| `INCIDENT_ARCHIVE_DAYS` | Delete closed/archived incidents older than this many days (default `365`). Set `0` to disable. Runs every 6 hours. |

Purge also removes the incident's dedicated radio set and Discord integration rows. Active incidents are never deleted.

Example Spaces setup:

```bash
# In stack env (entrypoint generates /etc/signalforge/s3cfg):
SPACES_ACCESS_KEY=your-key
SPACES_SECRET_KEY=your-secret
SPACES_ENDPOINT=nyc3.digitaloceanspaces.com
CALL_ARCHIVE_S3_URI=s3://your-space/signalforge-hub/call-archive
CALL_ARCHIVE_DELETE_LOCAL_AFTER_S3=true
```

## Radio Sets And Public Player

Authenticated session required for radio-set management. Public player routes are unauthenticated when a share token exists.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/radio-sets` | List user radio sets. |
| `POST` | `/api/v1/radio-sets` | Create a radio set. |
| `GET` | `/api/v1/radio-sets/{id}` | Read one radio set. |
| `PUT` | `/api/v1/radio-sets/{id}` | Update name/talkgroups. |
| `DELETE` | `/api/v1/radio-sets/{id}` | Delete a radio set. |
| `POST` | `/api/v1/radio-sets/{id}/share` | Generate a public player share token. |
| `DELETE` | `/api/v1/radio-sets/{id}/share` | Revoke a public player share token. |
| `GET` | `/public/player/{token}` | Public embeddable player page. Shows the MP3 stream URL and M3U/PLS playlist links. |
| `GET` | `/public/stream/{token}.mp3` | Continuous 64 kbps mono MP3 (22050 Hz) for VLC, foobar2000, and phone radio apps. Same share-token access as the WebSocket: unknown, revoked, and private tokens return 404. Silence frames keep the stream alive between calls. Clients that send `Icy-MetaData: 1` on HTTP/1.1 receive SHOUTcast title updates. VLC ignores those titles when it connects with HTTP/2. |
| `GET` | `/public/stream/logo.png` | Square 1024×1024 SignalForge station art for every share. `logo-512.png` is the same mark at 512×512. |
| `GET` | `/public/stream/{token}.m3u` | One-entry M3U playlist pointing at that share's MP3 stream. Entries include `tvg-logo` and `#EXTIMG` for the station art. |
| `GET` | `/public/stream/{token}.pls` | One-entry PLS playlist pointing at that share's MP3 stream. Includes `Logo1` for the station art. |
| `GET` | `/api/v1/radio-sets/playlist.m3u` | Authenticated M3U of every public share visible to the caller (own sets, or all sets for an admin). |
| `GET` | `/api/v1/radio-sets/playlist.pls` | Authenticated PLS of the same shares. |
| `GET` | `/public/ws/{token}` | Public WebSocket carrying call metadata and base64 audio atomically. Query: `seed=0` skips recent-call seeding; `format=mp3` transcodes non-MP3 clips to `audio/mpeg` (for embedded players). |
| `GET` | `/public/ws-meta/{token}` | Metadata-only WebSocket for the same radio set share token. Each message uses `cmd: "call_meta"` with no audio. Query: `seed=0` skips recent-call seeding. |
| `GET` | `/public/last-call/{token}` | Most recent call audio for a public share token. |

`STREAM_PUBLIC_URL`, when set to an origin such as `https://stream.p7hub.projectseven.us`, is the base the player page and the `.m3u` / `.pls` files advertise. That origin has to negotiate TLS as HTTP/1.1 only. The hub hostname keeps serving `/public/stream/`. `/api/v1/version` includes `streamPublicURL`.

Example VLC URL once that origin is in place:

```
https://stream.p7hub.projectseven.us/public/stream/share_<id>.mp3
```

The same path on the hub still plays audio:

```
https://p7hub.projectseven.us/public/stream/share_<id>.mp3
```

Open that URL with VLC's Media → Open Network Stream, or open the `.m3u` / `.pls` playlist. The browser player remains at `/public/player/{token}`.

Example `call_meta` frame:

```json
{
  "cmd": "call_meta",
  "id": 1124569,
  "talkgroup": 3247,
  "talkgroupLabel": "OKC PD Santa Fe",
  "talkgroupGroup": "Oklahoma City",
  "dateTime": 1781752255,
  "duration": 1.4142,
  "frequency": 853175000,
  "systemLabel": "OKWIN",
  "site": "Oklahoma",
  "sourceType": "PTT",
  "sourceLabel": "CANARY",
  "category": "ptt"
}
```

Field notes:

- **PTT** — `sourceType: "PTT"`, `category: "ptt"`, `sourceLabel` is the sender email prefix (or `PTT` when unknown). Virtual talkgroups `9000000`–`9999999` are always classified as PTT. PTT calls use the set's virtual talkgroup and appear on any share token for that set.
- **Canary** — detected when `talkgroupLabel` contains `CANARY` or `audioName` starts with `canary-`; `sourceLabel` becomes `CANARY` while `category` still reflects origin (`rf` for upload probes, `ptt` if sent via PTT).
- **Scanner** — `sourceType: "RF"`, `category: "rf"`, `sourceLabel` is the ingestion source label.

## Sources And Source Keys

Authenticated session required. Admins can manage all sources; regular users can manage their own sources.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/sources` | List ingestion sources visible to the user. |
| `PUT` | `/api/v1/sources` | Create or update a source profile. |
| `DELETE` | `/api/v1/sources/{id}` | Soft-delete a source. |
| `GET` | `/api/v1/sources/{id}/shares` | List users a source is shared with. |
| `PUT` | `/api/v1/sources/{id}/shares` | Update source sharing. |
| `POST` | `/api/v1/sources/{id}/keys` | Generate a source upload API key. |
| `GET` | `/api/v1/sources/{id}/keys` | List source API keys. |
| `DELETE` | `/api/v1/sources/{id}/keys/{keyId}` | Revoke a source API key. |

## Recorder Upload API

Public route authenticated by source API key.

| Method | Path | Purpose |
| --- | --- | --- |
| `POST` | `/api/call-upload` | Rdio Scanner-compatible call upload endpoint. |

Required multipart fields:

| Field | Meaning |
| --- | --- |
| `key` | Source API key generated in the hub console. |
| `talkgroup` | Talkgroup number. |
| `audio` | Audio file part. |

Common optional fields: `system`, `systemLabel`, `talkgroupLabel`, `talkgroupGroup`, `talkgroupTag`, `frequency`, `duration`, `audioName`, `audioType`.

Connectivity probe:

```bash
curl -F key=sk_live_REPLACE_WITH_SOURCE_KEY -F test=1 https://p7hub.projectseven.us/api/call-upload
```

A valid key returns HTTP `417` with `incomplete call data: no talkgroup`. That is the expected SDRTrunk-style probe response and means the key was accepted.

The Go recorder exposes the same check:

```bash
p7-recorder-go --config config.toml --check-hub
```

## Admin Operations

Admin session required.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/v1/users` | List users. |
| `PATCH` | `/api/v1/users/{id}` | Update user role/status. |
| `DELETE` | `/api/v1/users/{id}` | Delete a user. |
| `GET` | `/api/v1/audit-logs?limit=100` | List audit events. |

## WebSocket Console Feed

Authenticated session required.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/ws` | Console live call/status WebSocket. |

Use the browser client unless you are building a custom operator console.