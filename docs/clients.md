# Web UI and apps

Everything below talks to the one server at `https://omnigent.jorisjonkers.dev`. Findings are
from Omnigent 0.24.0's source; the live checks are in [verification.md](verification.md).

| Client | Where | How it signs in |
|---|---|---|
| Web UI | Any browser. Served by the server image itself, same origin, port 8000 | OIDC through auth-api; session cookie `__Host-ap_session` |
| Desktop app | macOS only (Apple silicon and Intel downloads from omnigent.ai). No Linux build: the desktop uses the web UI | System browser to `<server>/auth/login` with PKCE; the server hands the result to the app on `http://127.0.0.1:<port>/callback`. The refresh grant is kept in `~/.omnigent/oidc_tokens.json`, encrypted with the keychain |
| iOS app | Apple's sign-in sheet | Callback `ai.omnigent.ios:/oauth/callback`, handled by the server |
| Android app | Auth Tab; APK or F-Droid | Callback `ai.omnigent.android:/oauth/callback`, handled by the server |
| CLI (`omnigent`) | Hosts and the coordinator's machine | `omnigent login <server>`: browser ticket with a confirmation code |

**auth-api needs only one redirect URI**, `https://omnigent.jorisjonkers.dev/auth/callback`. The
apps' loopback and custom-scheme callbacks travel in `state`, and the server redirects to them
itself, after checking them against its own list (loopback with an explicit port, or the two
app schemes).

**The desktop app and the host service.** On the laptop, the app adopts a host daemon it finds
running (the `omnigent host enable` service) and leaves it running when it quits. It stops only
processes it started itself. One host per host id, so the app does not start a second one.

**Ingress.** The server needs WebSockets for runner tunnels and the UI. The Project's exposure is
`proxied: false`, so no forward-auth sits in front: `/auth/*`, `/oauth/token`,
`/.well-known/omnigent.json` and `/health` must be reachable without a session, and the server
enforces sign-in itself. Upstream sets no body-size or timeout requirement for ingress-nginx; a
tunnel idle longer than the edge's read timeout reconnects.
