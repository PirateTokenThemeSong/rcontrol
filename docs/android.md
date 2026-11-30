# Android guide

The app is a native Android client (minSdk 26). It talks to the server over your
LAN, and — if you turn on remote access on the PC — from anywhere through that
PC's Cloudflare tunnel.

## Install

Grab `rcontrol-*.apk` from the [latest release](https://github.com/PirateTokenThemeSong/rcontrol/releases)
and open it on the phone. Android will ask you to allow installing from the
browser. Releases are debug-signed for now, so a build from a different CI run
may need the old app uninstalled first.

No special permissions: plain internet access is enough.

## Pair with a QR code

The fastest way in, and the way that needs no typing at all:

1. On the PC, click the tray icon to open the settings page.
2. Point the phone at the **QR code** — either straight from the camera app, or
   with the QR button in the top bar of the app (then **Scan QR** in settings).
3. The app opens a pairing screen, pairs, and drops you into the session.

What happens behind the scenes: the QR carries the PC's addresses plus a
one-time code. The phone trades that code for the access token, so the token
itself is never in a photograph. The code lapses after five minutes and works
once; if it has expired the app says so and the PC mints a new one when you
reload the page.

## Home

- **Your PC** — the saved target, its address and where it answered from:
  `online` (same Wi-Fi), `remote` (over the internet) or `offline`.
- **Connect** — finds the PC and opens the control screen. It tries your Wi-Fi
  first, then the tunnel address it already knows, then asks the announce
  channel for a newer one — so a PC whose address changed still connects, with
  no input from you.
- **Wake** — opens the wake screen (needs a wake method, see below).
- **QR button** (top bar) — scan a pairing code at any time, e.g. after
  reinstalling or pairing a second phone.
- **On your network** — **Scan** broadcasts a discovery probe (UDP 7946) and
  lists PCs that answer. Tap one to connect; its address is remembered.
- **Gear** — settings.

If nothing is set up yet, the card offers **Set up PC** and **Scan QR**.

## Control

- **Stream** — the live desktop.
- **Power** — one row that opens a menu: Sleep, Lock, Turn displays off, then
  Shut down / Reboot (both ask for confirmation).
- **Windows / Apps** — a segmented switcher:
  - *Windows* — open windows, tap to focus; the front one is marked `active`.
  - *Apps* — search the Start Menu, tap to launch, pin the ones you use.
  - Six rows show at a time; **Show all** expands.
- **Locked card** — appears instead of the switcher when Windows is locked; type
  the PIN or password to unlock (requires the
  [helper](server.md#unlock)).
- **Disconnect** — top right.

## Settings

### Connection

- **PC name** — a label for the Home card.
- **Address** and **Port** — where the server listens (usually the LAN address
  shown in the server settings, port `7945`).
- **Remote address** — filled in automatically once the PC has remote access on
  (and refreshed on every connection from your Wi-Fi). Clear it to stay on the
  LAN only.
- **Pairing** — **Scan QR** is the easy path; if there is no camera, type the
  six-digit PIN from the PC and tap **Pair**. Either way the app stores a token;
  the token is never displayed or edited. **Unpair** forgets it.

### Stream

- **Frames per second** — 1–15.
- **JPEG quality** — 30–90.
- **Max width** — 320–1920 px; the frame is scaled down before encoding.

Lower values are smoother on weak Wi-Fi. They are applied when the session
starts.

### Wake on LAN

- **MAC address**, **Broadcast** (e.g. `192.168.1.255`) and **Port** (9). Leave
  the MAC blank to skip the magic packet.
- **Custom wake request** — a fully configurable HTTP request (method, URL,
  headers, body) sent before waiting. Useful for Home Assistant, a router API or
  a Raspberry Pi that wakes the PC.

Example for Home Assistant (create a long-lived token in your HA profile and
point the request at a button or script):

```
Method:  POST
URL:     http://homeassistant.local:8123/api/services/button/press
Headers: Authorization: Bearer <token>
         Content-Type: application/json
Body:    {"entity_id":"button.my_pc"}
```

After sending the signal, the app polls `GET /health` every 2.5 s for up to five
minutes and opens the control screen when the server answers.

### About

Version, plus what the connection needs.

## Locked screen

When the PC is locked the stream shows the lock screen until the sign-in desktop
takes over, at which point the video freezes (that desktop cannot be captured).
Use the unlock card: the helper types the PIN/password and the stream returns
when the desktop does.

## Notes

- On the same Wi-Fi it just works. Away from home it works if **Remote access**
  is on in the PC settings page; if it is, the app says `remote` on the Home
  card.
- Discovery uses UDP broadcast, which does not cross subnets — with remote
  access on, the app does not need it.
- A sleeping or shut-down PC cannot be reached from outside. Waking needs
  something always-on in the house (point the custom wake request at it).
