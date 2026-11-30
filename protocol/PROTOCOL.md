# RControl wire protocol — v1

Transport: HTTP + WebSocket on one TCP port. Default `7945`.
Discovery: UDP port `7946`.
Remote access (optional): a Cloudflare quick tunnel in front of the same port,
plus an announce channel on `ntfy.sh` that publishes the tunnel's current URL
(§9). Nothing else changes: the same routes, the same auth, the same frames.

## 1. Discovery (UDP broadcast)

Client broadcasts (255.255.255.255:7946, also 239.0.0.1 multicast-ready):

```
RC_DISCOVER v1
```

Server replies via unicast UDP JSON (one datagram):

```json
{
  "name": "DESKTOP-RICKY",
  "id": "a3f1-...",
  "addr": "192.168.1.20",
  "port": 7945,
  "version": 1,
  "auth": true,
  "remote": "https://calm-fox-rapid.trycloudflare.com"
}
```

`auth=false` means server runs with `--no-auth` and `/ws` accepts no token.

`remote` (omitted when remote access is off) is the current public tunnel URL.
A phone on the same Wi-Fi picks it up for free and stores it, so a changed
address repairs itself without asking the announce channel.

Android also supports manual IP entry — discovery is convenience only.

## 2. Pairing (HTTP)

Server generates a 6-digit PIN on first run (shown on PC console, stored in
`~/.rcontrol/pin`). Token stored in `~/.rcontrol/token`.

```
POST /pair
Content-Type: application/json

{"pin": "482-913"}
```

Scanned QR codes pair with a one-time code instead of the PIN:

```
POST /pair
Content-Type: application/json

{"code": "XBTJFQN7"}
```

A pairing code is 8 characters from `ABCDEFGHJKMNPQRSTUVWXY346789` (no
look-alikes), valid for **5 minutes**, and **single use**: redeeming it burns
it, so a photo of the screen is worthless afterwards. Minting a new code
invalidates the previous one. Codes are never persisted — a restart simply
drops them. Comparison ignores case, spaces and dashes.

Responses for both `pin` and `code`:

- `200 {"token":"<opaque>","name":"DESKTOP-RICKY","id":"a3f1-…","port":7945,"remote":"https://…"}`
  — one round trip is enough to finish setup on the phone (`remote` is omitted
  when remote access is off)
- `401 {"error":"bad pin"}` — wrong PIN
- `401 {"error":"that QR code expired or was already used — refresh it on the PC"}`
  — code is dead; mint a new one (the app shows this verbatim)
- `400 {"error":"missing pin or code"}` — neither field present
- `429 {"error":"too many attempts, wait a minute"}` with `Retry-After: 60`
  — more than 10 attempts/min from one client
- `423 {"error":"already paired"}` — not used in v1, the token never expires

### 2b. Pairing deep link (what the QR contains)

The settings page renders a QR with this link. A phone that scans it — with the
rcontrol app or the stock camera app — is paired and configured without typing:

```
rcontrol://pair?v=1&c=XBTJFQN7&h=http%3A%2F%2F192.168.1.20%3A7945
   &r=https%3A%2F%2Fcalm-fox.trycloudflare.com&n=DESKTOP-RICKY&id=a3f1c9d2
```

| param | meaning |
|-------|---------|
| `v`   | link version (1); a higher value must be refused, not guessed |
| `c`   | one-time pairing code |
| `h`   | LAN base URL (optional) |
| `r`   | public base URL (optional) |
| `n`   | PC name, for the label |
| `id`  | stable server id, so the phone can tell PCs apart |

At least one of `h`/`r` is required. Parameters are percent-encoded and written
in alphabetical order (`+` means space), so the same inputs always produce the
same QR. **The long-lived token is never in a QR** — the phone trades the code
for the token via `POST /pair`.

Health (no auth):

```
GET /health → 200 {"ok":true,"version":1,"name":"DESKTOP-RICKY","remote":"https://…"}
```

## 3. Authentication

Every route except `/health` and `/pair` needs the token. Send it in a header:

```
X-RControl-Token: <token>
```

`Authorization: Bearer <token>` is also accepted. `?token=<token>` still works
for curl and old builds, but it is deprecated: over a tunnel the URL is written
into proxy logs, and a token must never be logged. A present-but-wrong header is
never ignored in favour of a valid query token.

## 3b. Control + screen (WebSocket)

```
GET /ws            (with the auth header above)
```

Auth failure → close code `4401`.

### Server → client

- **Binary messages = one JPEG frame** (latest screen, scaled per quality setting).
  Decode directly, no envelope. First byte is always `0xFF` (JPEG SOI).
- **Text messages = JSON events**, e.g. `{"type":"hello","width":1920,"height":1080,"fps":5}`.

### Client → server (JSON text only)

```json
{"type": "ping"}
{"type": "quality", "fps": 5, "jpeg": 70, "maxWidth": 960}
{"type": "power", "action": "shutdown"}
{"type": "launch", "app": "steam"}
```

| type    | fields | notes |
|---------|--------|-------|
| `ping`  | — | server replies `{"type":"pong"}` |
| `quality` | `fps` 1–15, `jpeg` 30–90, `maxWidth` 320–1920 | live-adjusts capture loop |
| `power` | `action`: `shutdown\|reboot\|sleep\|lock\|display` | `shutdown`/`reboot` have 5 s delay; `display` turns monitors off (any input wakes them); reply `{"type":"power-ack","action":"..."}` |
| `launch` | `app`: allowlist id (see §6) | reply `{"type":"launch-ack","app":"..."}` or `{"type":"error",…}` |
| `windows` | — | reply `{"type":"windows","windows":[…]}` (see §8) |
| `focus` | `id`: window id from `windows` | reply `{"type":"focus-ack","id":"..."}` or `{"type":"error",…}` |

Unknown types → `{"type":"error","error":"unknown type"}`. Never crash on bad input.

## 4. MJPEG fallback (HTTP, optional but implemented)

```
GET /stream?token=<token> → multipart/x-mixed-replace JPEG stream
```

Useful for debugging with `curl` / browser. Android uses WebSocket by default.

## 5. Security model (v1)
- Opaque 32-byte token, constant-time compare; preferred in a header, never
  logged (`§3`).
- No TLS locally (LAN assumption). Remotely, TLS is terminated at Cloudflare,
  so the token crosses the internet encrypted; the tunnel origin is
  `http://127.0.0.1:<port>`, so the tunnel is the only remote path.
- Rate-limit `/pair` (max 10 attempts/min per client) — prevents PIN brute
  force. Behind the tunnel the real client is taken from `CF-Connecting-IP`,
  otherwise one phone would exhaust a shared loopback bucket.
- Pairing codes: 8 chars, 5-minute TTL, single use (`§2`).
- Remote access is opt-in per PC and can be switched off at any time, which
  kills the tunnel and the public URL with it.
- App launching: `apps.json` allowlist plus Start Menu search. Start Menu ids
  are validated to stay inside the real Start Menu / applications dirs; the
  phone sees ids + labels, never command paths.
- Future: TLS, per-device tokens, mouse/keyboard (v2).

## 6. App launching

Allowlist file `~/.rcontrol/apps.json` (override with server flag `--apps`;
a sample is created on first run):

```json
{
  "steam":   {"label": "Steam",   "windows": "C:\\Program Files (x86)\\Steam\\steam.exe", "linux": "steam"},
  "notepad": {"label": "Notepad", "windows": "notepad.exe"}
}
```

Per entry: `label`, one command per OS (`windows`/`linux`/`darwin`),
optional `args` array and `dir` working directory. Unknown ids and ids
without a command for the server OS are rejected without executing anything.

- `GET /apps?token=…` → `200 {"apps":[{"id":"steam","label":"Steam"}]}`
- `POST /launch?token=…` body `{"app":"steam"}` → `200 {"type":"launch-ack","app":"steam"}`
- WS `{"type":"launch","app":"steam"}` → `{"type":"launch-ack","app":"steam"}`
- `GET /search?token=…&q=steam` → installed Start Menu apps matching the query
  (Windows `.lnk`, Linux `.desktop`), capped at 25. Launch them with the same
  `/launch` / WS message using the returned `startmenu:…` id. Paths are
  containment-checked server-side.

## 7. Wake flow (client-side, phone polls until online)

The sleeping PC can't run the server, so waking is initiated by the phone:

1. (option A) Phone sends a WoL magic packet directly (UDP, default
   `255.255.255.255:9`) to the PC's MAC.
2. (option B) Phone fires a **fully user-configurable HTTP request** —
   method, URL, headers, body — at whatever wakes the PC on your network
   (router API, Home Assistant, always-on Pi). Both can be used together.
3. Phone polls `GET /health` every ~2.5 s (5 min timeout) until `200 {"ok":true}`,
   then opens the control session.

All wake settings (MAC, broadcast, HTTP request) are stored on-device and
editable in the app's Wake screen. Requires WoL enabled in BIOS + NIC
("allow this device to wake the computer").

## 8. Open windows (focus switcher)

Windows-only in v1 (`EnumWindows` + `SetForegroundWindow`, with restore for
minimized windows). The list is in z-order, front-most first; `id` is an opaque
handle that only means anything while that window exists.

- `GET /windows?token=…` → `200 {"windows":[{"id":"68058","title":"notes.txt — Editor","active":true,"minimized":false}]}`
- `POST /focus?token=…` body `{"id":"68058"}` → `200 {"type":"focus-ack","id":"68058"}`
  (400 if the window is gone or Windows refuses the switch)
- WS `{"type":"windows"}` → `{"type":"windows","windows":[…]}`
- WS `{"type":"focus","id":"68058"}` → `{"type":"focus-ack","id":"68058"}`

Tool windows and owned popups are filtered out, and at most 64 windows are
listed. The phone never sees process ids or handles beyond these opaque ids.

## 8b. Icons

`GET /icon?token=…&kind=app|window&id=…` → `image/png` (64×64), the real icon:
apps resolve to their exe (allowlist) or `.lnk` (Start Menu) and go through
`SHGetFileInfo`; windows go through `WM_GETICON` with the owning process exe as
fallback. `404` when there is none — the app then shows its letter/glyph
placeholder.

## 9. Locked session

`GET /lockstate?token=…` → `{"locked":true}`. The WebSocket pushes
`{"type":"locked","locked":…}` whenever the state changes (checked once a
second), and answers `{"type":"lockstate"}` with the current value. The window
list at `GET /windows` also carries `locked`.

Unlocking needs the optional SYSTEM helper (`apps/server/cmd/rcontrol-unlock`),
installed once as admin:

```
rcontrol-unlock.exe -install      # copies to %ProgramData%
control, starts service
rcontrol-unlock.exe -uninstall
```

It listens on `127.0.0.1:7947` with a random token in
`%ProgramData%
control\helper.token` (ACLs: SYSTEM/Admins full, Users read).
On request it spawns a typist in the active session with the winlogon token,
sets `TokenUIAccess` on it (without it `SendInput` returns Access denied on the
secure desktop), switches the thread to the input desktop (GENERIC_WRITE + the
TigerVNC desktop mask), presses F15, **re-attaches** to the input desktop
(pressing a key moves the session from the lock wallpaper to the secure
sign-in desktop), types the secret and presses Enter.

- `POST /unlock?token=…` body `{"secret":"1234"}` → `200 {"type":"unlock-ack"}`,
  `400 {"error":"…"}` (helper missing/failed), `429` after 10 attempts/min per IP.
- The secret is never stored; the app clears it when `locked` flips to false.

Note: while the secure sign-in desktop is up, screen capture (which runs in
the user session on the default desktop) returns no frames, so the stream
freezes until the unlock succeeds or the user signs in at the keyboard.

## 9. Remote access (optional)

Off by default; enabled from the settings page (or `"remote": true` in
`~/.rcontrol/config.json`).

### 9a. Tunnel

The server runs **cloudflared** (`cloudflared.exe`, downloaded once into
`~/.rcontrol` on first enable) as a child process:

```
cloudflared tunnel --url http://127.0.0.1:<port> --no-autoupdate \
            --metrics 127.0.0.1:20241
```

A *quick tunnel* needs no Cloudflare account, no domain and no port forwarding,
and works behind CGNAT — that is what keeps remote access zero-setup. In
exchange Cloudflare assigns a random hostname:

```
https://<words>-<words>-<words>-<words>.trycloudflare.com
```

which **changes every time cloudflared starts**. The server reads it from the
metrics endpoint (`GET 127.0.0.1:20241/quicktunnel` →
`{"hostname":"…"}`) and, as a fallback for older builds, greps its log output
for `https://*.trycloudflare.com`. The process is supervised: it restarts with
exponential backoff (5 s → 2 min) and the URL is advertised again.

### 9b. Announce channel

So the phone can learn a URL it was never told, the server publishes it to
`https://ntfy.sh` — a public pub/sub service with no accounts.

Topic, derived from the pairing token (**one-way**, so the topic is a
capability rather than a leak):

```
topic = "rc-" + hex(sha256("rcontrol/announce/v1:" + token))[:16]
```

Message (`POST https://ntfy.sh/<topic>`, body is the JSON below, headers
`Cache: yes`, `X-Title: rcontrol`, `X-Priority: low`):

```json
{
  "v": 1,
  "id": "a3f1c9d2",
  "url": "https://calm-fox-rapid.trycloudflare.com",
  "ts": "2025-01-14T20:31:07Z",
  "sig": "e9229598dd013602bc9c55c60f92fd4f"
}
```

```
sig = hex(HMAC-SHA256(token, id + "\n" + url + "\n" + ts))[:32]
```

The signature is the anti-hijack measure: without it, anyone who learned the
topic could announce *their* server and harvest the token from the phone. The
phone verifies the signature **and** that `id` matches the PC it was paired
with, and ignores anything else.

Published when the URL changes, on startup, and on a **6-hour heartbeat** —
`Cache: yes` keeps a message readable for roughly 12 hours, so a fresh record
is almost always available. Publishing failures retry at 0 s / 3 s / 10 s.

The phone reads it back with:

```
GET https://ntfy.sh/<topic>/json?poll=1&since=all
```

one JSON event per line; keep events with `"event":"message"`, parse
`message`, verify `sig`, and take the newest by `time`. A phone that was offline
for a while still finds the latest address in the cache. Right after a publish
the read can come back empty while the service replicates, so the client retries
once.

### 9c. Connect order (phone side)

1. **LAN** — `http://<host>:<port>/health`. Fastest, and the reply carries the
   current `remote` URL, which the phone stores.
2. **Known tunnel URL** — `https://…/health`.
3. **Announce channel** — resolve (§9b), verify, then `https://…/health`.

Wake-on-LAN still cannot cross the internet: waking a sleeping PC needs an
always-on device in the house (the phone's configurable wake request can point
at one) or a manual power-on.

### 9d. Settings API (loopback only, no auth — the page is local)

- `GET /api/pair` → `{"link":"rcontrol://pair?…","code":"XBTJFQN7","lan":"…","remote":"…","expiresIn":299}`
  (mints a code if none is active, reuses the active one otherwise, so reloading
  the page does not invalidate the QR in front of you)
- `GET /api/qr.png?size=320` → `image/png` of the current link, `no-store`
- `POST /api/paircode` → `{"code":"…","expiresAt":"…","expiresIn":300}`
- `POST /api/remote` body `{"enabled":true|false}` → applies and persists
- `GET /api/state` → adds `remote{state,url,detail,topic,published,lastAnnounceAge,announceError}`
