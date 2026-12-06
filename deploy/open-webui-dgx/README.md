# Open WebUI on the AskOrAct DGX

This deployment runs an ARM64 image built from the pinned official Open WebUI
v0.9.1 source on the DGX Spark. The image is published to private GHCR. The
container is bound to host loopback only; the public route uses the existing
Hostinger VPS and `bot.ekddigital.com`. The directory name and an obscure URL
are not security controls.

The existing `ekdbot.ekddigital.com` deployment remains unchanged. This host
uses the existing PostgreSQL database on the Hostinger VPS; its connection URL
is currently stored in Vercel Production as `DATABASE_URL`. Only Open WebUI's
own migrations may be run against it. Back up the database before first
startup. The Go migration tool must never be used on this database.

## Host files and runtime

Copy `compose.yaml` and a private `.env` file to
`/home/ci2p/.local/share/ekdbot/open-webui/` on the DGX. Keep `.env` out of
version control and set its permissions to `0600`. The persistent application
data is stored beside the Compose file in `data/`; Docker keeps the image
layers in its own system-managed store. The mode-`0600` `.env` file must define:

```text
DATABASE_URL=<existing Hostinger VPS PostgreSQL URL>
WEBUI_SECRET_KEY=<stable random secret generated on the DGX>
ENABLE_SIGNUP=false
ENABLE_INITIAL_ADMIN_SIGNUP=false
```

The production Compose file also enforces `WEBUI_NAME=EKDBot`,
`ENABLE_SIGNUP=false`, `ENABLE_INITIAL_ADMIN_SIGNUP=false`,
`WEBUI_AUTH_COOKIE_SECURE=true`, and `WEBUI_SESSION_COOKIE_SECURE=true`.
`WEBUI_NAME` retains the upstream `Open WebUI` attribution in the displayed
name. The upstream license permits changing its branding only while direct
end-user access stays at or below 50 individuals in any rolling 30-day period;
otherwise restore the upstream branding or obtain written/enterprise
permission. The current database contains one user.

For a fresh deployment only, enable initial-admin signup while the service is
loopback-only and the user table is empty, create the owner account, then
disable it before enabling public ingress. Never share the administrator
password in chat.

Model-provider/GPU connections are configured separately after the
application is healthy; the Open WebUI container does not need host GPU access
to serve its UI and API.

## Public ingress

The planned route is:

```text
browser --HTTPS--> bot.ekddigital.com --> Hostinger VPS Nginx
       --loopback reverse SSH tunnel--> DGX 127.0.0.1:8080
```

The Hostinger DNS `A` record and Nginx HTTPS route for `bot` are active. Nginx
proxies WebSocket and streaming requests over a persistent, loopback-only
reverse SSH tunnel. Public `/ready` returns 200. Do not expose port 8080 on the
DGX or point the existing EKDBot domain at the new host. Owner sign-in still
requires a final interactive smoke test.

The local source files `open-webui-tunnel.service`, `nginx-http.conf`, and
`nginx-https.conf` document the active deployment configuration. Review them
before changing the installed system service or Nginx site. The HTTP-only
configuration is only for ACME certificate issuance.

## SSH tunnel hardening

The DGX-to-VPS tunnel uses a dedicated key at
`/home/ci2p/.ssh/id_ed25519_openwebui_tunnel`. Its VPS authorized-key entry
must restrict forwarding to `127.0.0.1:18080` and disable interactive access.
Do not reuse the broader Hostinger key or expose the reverse-forward port
outside VPS loopback. The systemd unit is installed and enabled; the exact
reverse forward and host-key pinning were verified.

## Image update and automatic deployment

The GitHub Actions workflow builds ARM64 images from the pinned Open WebUI
source on pushes to `main` and publishes immutable commit tags to private
GHCR. It advances the `main` tag automatically only when the migration
fingerprint matches the last promoted image. The first release is eligible
only when its migration fingerprint matches the checked-in v0.9.1 baseline.
Migration-changing releases require a manual workflow dispatch after a fresh
production database backup is confirmed.

The Spark systemd poller checks the private `main` tag every five minutes.
Before promotion, it starts the candidate on loopback port 8081 with a
separate candidate data directory and SQLite database, checks readiness, and
verifies migration logs. It then promotes the immutable image digest on port
8080; a failed health check restores the prior release. The candidate must
never connect to the production PostgreSQL database.

For registry access, install a read-only GHCR token as
`/home/ci2p/.local/share/ekdbot/open-webui/ghcr-read-token` with owner
`ci2p` and mode `0600`. Docker credentials are stored in the same directory's
`docker-auth/` subdirectory with mode `0700`. Do not put either credential in
the repository or chat. The poller and workflow artifacts are checked in, but
automatic rollout is not active until the token is installed, the first
private image is published, and the systemd units are installed and enabled.
Pushes to feature branches do not deploy; merge to `main` to release.

## Deployment status

- The official `v0.9.1` image is running and healthy on the DGX. Compose binds
  host port `8080` to `127.0.0.1` and mounts the existing persistent `data/`.
- The private-GHCR build and rollout workflow is being configured. The poller
  timer is not installed and automatic deployment is not yet active.
- The existing PostgreSQL database is in use, Open WebUI tables are present,
  and the pre-migration backup exists at
  `/home/ci2p/.local/share/ekdbot/backups/pre-openwebui-20261205-19618bbb.dump`.
- The private `.env` is mode `0600`; the only database user is the owner.
  Public signup and initial-admin signup are disabled. The Compose file forces
  both authentication cookie security flags on.
- The restricted tunnel service is active and public
  `https://bot.ekddigital.com/ready` returns 200. Owner sign-in has not yet
  been independently verified.
- The existing `ekdbot.ekddigital.com` deployment has not been changed.
