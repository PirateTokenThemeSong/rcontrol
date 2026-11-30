# Internal: architecture

## Shape

```
rcontrol/
  apps/server/          Go server (Windows-first)
    cmd/rcontrol-unlock optional SYSTEM helper for the lock screen
    internal/
      admin/            loopback settings UI (127.0.0.1:7948) + /api/*
      announce/         publishes the tunnel URL to ntfy.sh (token topic, HMAC)
      auth/             PIN + token store, pairing codes, rotation
      config/           ~/.rcontrol/config.json
      desktop/          window list, focus, lock detection, window icons
      discovery/        UDP responder (includes the current tunnel URL)
      icons/            HICON → PNG extraction
      launch/           allowlist + Start Menu search + launch
      pairlink/         rcontrol://pair?… deep link (the pairing QR)
      power/            shutdown/reboot/sleep/lock/display
      remote/           tunnel + announce glue, heartbeat, status
      screen/           GDI capture (Windows), scrot/grim (Linux)
      startup/          "start at login" entry
      transport/        HTTP + WebSocket routes
      tray/             Win32 notification-area icon
      tunnel/           supervises cloudflared (download + restart backoff)
      unlock/           client for the helper
  apps/android/         Kotlin + Compose app (:app)
  protocol/PROTOCOL.md  wire format (source of truth)
  brand/                launcher PNG exports + SVG
  docs/                 user docs; docs/internal/ for this
  .github/workflows/    release + nightly
```

## Transport

One TCP port (default 7945) carries everything:

- `GET /health` — unauthenticated liveness, used by the wake poller; carries
  the current tunnel URL when remote access is on.
- `POST /pair` — PIN or one-time QR code → token, rate-limited.
- `GET /apps`, `/search`, `/launch`, `/windows`, `/focus`, `/icon`, `/unlock`,
  `/lockstate` — token-authenticated JSON/PNG.
- `GET /ws` — the session: binary messages are JPEG frames, text messages are
  JSON events (`hello`, `quality`, `power`, `launch`, `windows`, `focus`,
  `locked`, acks, errors).
- `GET /stream` — MJPEG fallback.

The token travels in `X-RControl-Token` (or `Authorization: Bearer`), never in
the URL: over a tunnel the URL is written to proxy logs. `?token=` is still
accepted for curl.

The WebSocket writer serialises all frames/acks through a mutex (Gorilla allows
one writer). Discovery is a separate UDP responder on 7946.

`protocol/PROTOCOL.md` is the source of truth for payloads; update it with any
wire change.

## Server lifecycle

1. Load `~/.rcontrol` credentials (server id, PIN, token) and the apps
   allowlist (sample created on first run).
2. Bind the HTTP listener, start the UDP responder.
3. Start the settings server on loopback and the tray icon.
4. Block until Ctrl-C/SIGTERM; the tray's Exit and the settings page's Exit call
   the same shutdown path.

Restarting writes the port to `config.json`, spawns a fresh process and exits;
the child retries the listener for a few seconds to survive the handover.

## Remote access

Off by default; opt-in per PC from the settings page.

```
settings ──► tunnel.Manager ──► cloudflared.exe ──► https://x.trycloudflare.com
                    │                                        │
                    └──► remote.Manager ──► announce ──► ntfy.sh/<token topic>
                                                     (HMAC-signed payload)
```

`tunnel.Manager` downloads `cloudflared` on first use, runs it against
`http://127.0.0.1:<port>`, reads the hostname from the metrics endpoint
(`/quicktunnel`, with log scraping as a fallback) and restarts it with
exponential backoff. Because the hostname changes on every start,
`remote.Manager` republishes it whenever it changes and on a 6-hour heartbeat;
the phone resolves it from the announce channel, or picks it up from
`/health.remote` and the discovery reply while it is on the same Wi-Fi.
See `protocol/PROTOCOL.md` §9 for the exact payloads.

## Auth

- 6-digit PIN (`auth.Store.CheckPIN`), normalised for dashes/spaces.
- Pairing codes: 8 chars, 5-minute TTL, single use, never persisted
  (`auth.Store.NewPairCode`).
- 32-byte token, constant-time compare, stored `0600`, sent as a header.
- `/pair` is limited to 10 attempts/minute per client; behind the tunnel the
  client is taken from `CF-Connecting-IP`.
- One token for all devices; **Unpair all** rotates it (and strands the old
  announce topic, which is derived from the token).
- No TLS locally: the token is a bearer secret on the LAN. Over the tunnel,
  Cloudflare terminates TLS.

## Windows-specific behaviour

- **Capture** — GDI `BitBlt` of the primary display at true physical pixels.
  The process declares per-monitor DPI awareness in an `init()`, otherwise
  `GetSystemMetrics` returns scaled dimensions and the frame is a cropped corner
  on a 125%/150% display.
- **Windows list** — `EnumWindows`, filtered to visible, unowned, non-tool
  windows, in z-order. Focus restores minimised windows and uses
  `AttachThreadInput`/`BringWindowToTop`/`SetForegroundWindow`, with an Alt
  fallback.
- **Icons** — apps resolve to their exe or `.lnk` and go through
  `SHGetFileInfo`; windows use `WM_GETICON`, falling back to the owning
  process's exe. `HICON` is drawn into a 32-bit DIB and encoded as PNG.
- **Lock detection** — the foreground process is `LockApp.exe` / `LogonUI.exe`.
- **Unlock** — the helper runs as a SYSTEM service, spawns a typist in the active
  session with the winlogon token, sets `TokenUIAccess` (without it `SendInput`
  is denied on the secure desktop), switches to the input desktop with the
  TigerVNC rights mask, presses F15 and **re-attaches** (that key moves the
  session to the secure desktop), then types the secret and Enter.
- **Tray** — a message-only Win32 window + `Shell_NotifyIcon`; left click opens
  the settings URL, right click builds a popup menu with Settings / Open data
  folder / Exit. The icon is rendered from the transparent PNG and cropped to
  its alpha bounds so it fills the notification area.
- **Startup** — a hidden `.vbs` in the user's Startup folder runs the exe.

## Data

| Path | Contents |
|---|---|
| `~/.rcontrol/server_id` | stable discovery id |
| `~/.rcontrol/pin` | pairing PIN |
| `~/.rcontrol/token` | access token |
| `~/.rcontrol/apps.json` | allowlist |
| `~/.rcontrol/config.json` | saved port, remote-access switch |
| `~/.rcontrol/cloudflared.exe` | tunnel binary, downloaded on first use |
| `%ProgramData%\rcontrol\` | helper exe, helper token, helper log |

## Platform support

| Capability | Windows | Linux | macOS |
|---|---|---|---|
| Stream | GDI | `scrot`/`import`/`grim` | no |
| Power | full | systemctl/loginctl/xset | display only |
| Launch | allowlist + Start Menu | allowlist + `.desktop` | allowlist only |
| Windows / icons / lock / unlock | yes | no | no |

The network, auth and protocol layers are portable; OS features are behind
build tags with stubs.

## Android

- One module, Compose, no XML layouts. Strings live in
  `res/values/strings.xml`; add `values-<lang>/strings.xml` for translations.
- Theme is the "Ice" palette: flat fills only, no gradients.
- Screens: Home (actions), Control (stream/power/switcher), Wake, Settings
  (everything typed lives here).
- `net/` holds plain suspend functions over OkHttp; `RControlClient` owns the
  WebSocket and exposes frames/lock state as Compose state.
- `net/Connect.kt` decides *where* to connect: LAN, then a known tunnel URL,
  then the announce channel. Screens only ever see `SessionState.base`.
- `net/PairLink.kt` + `net/Remote.kt` mirror `internal/pairlink` and
  `internal/announce`; the JVM unit tests in `app/src/test` pin the shared
  constants with vectors generated by the Go code.
- Pairing arrives either from the in-app scanner (Play Services code scanner,
  no camera permission) or from a `rcontrol://pair?…` VIEW intent.
- The APK is debug-signed in CI for now.

## Known limitations

- No TLS locally, one shared token, no per-device revocation (Unpair rotates
  all).
- Remote access depends on cloudflared quick tunnels: Cloudflare rate-limits
  them and calls them non-production, and the hostname changes on every start.
- The announce channel is a public service (ntfy.sh) keyed by the pairing token;
  it carries the public URL and nothing else.
- `cloudflared.exe` is downloaded over HTTPS from the official GitHub release
  without a checksum or signature check.
- No mouse/keyboard input — the stream is view-only apart from the unlock text.
- The secure sign-in desktop cannot be captured, so the stream freezes there.
- One session per PC; no multi-monitor selection.
