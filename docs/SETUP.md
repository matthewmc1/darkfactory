# darkfactory — Desktop & Remote Engineer Host Setup Guide

This guide covers **both** environments required for day-to-day work:

1. **Part A — Desktop Workstation Setup (macOS / Linux):** Local dev mode (`df dev`), CLI client (`df`), desktop browser PWA, and phone/Tailscale remote connectivity.
2. **Part B — Hardened Remote Engineer Host Setup (Ubuntu 24.04 + Tailscale):** Terraform provisioning, Ansible hardening, Tailscale SSH (`12h` Check Mode + `tsrecorder`), GitHub App branch-scoped tokens, and one-time `claude` / `agy` OAuth login.
3. **Part C — Phone Setup (iOS & Android PWA + Redacted Push):** Zero-app-store installation over Tailscale Serve.

---

## Part A: Desktop Workstation Setup (macOS & Linux)

### 1. Prerequisites
- Go 1.25+, Node 22+ / `npm`, `git`, `tmux`
- **Tailscale** client signed into your organization's tailnet (for connecting to remote hosts)
- Optional power-user tools: `herdr`, `mosh`, `claude`, `agy`, Docker Desktop / OrbStack

### 2. Install the `df` CLI & Verify Prerequisites
```bash
# Optional: pass your remote Tailscale gateway URL as arg 1
bash scripts/setup-desktop.sh https://<darkfactory-host>.<tailnet>.ts.net
```
Or via `Makefile`:
```bash
make install-desktop
```

Run diagnostics anytime:
```bash
df doctor --local
df doctor --remote https://<darkfactory-host>.<tailnet>.ts.net
```

### 3. Run Local Desktop Mode (`df dev`)
Start a zero-root, loopback-only control plane with embedded PWA, shared SQLite WAL Task/Scope-Lock engine, and local `tmux` backend:
```bash
df dev --listen 127.0.0.1:8443
```
Open `http://127.0.0.1:8443` in your browser to inspect:
- **Inbox:** Pending approvals with 1-tap Approve/Deny & diff previews.
- **Tasks:** Shared AI-native Kanban board with labels (`planned`, `picked-up`, `in-progress`, `blocked`, `done`), scope-lock chips, and 1-tap **Spawn Agent**.
- **Sessions:** Semantic timeline, 1-tap Switch Model (`Claude Max` ↔ `Gemini Ultra`), Read-Only Share links, and live `xterm.js` terminal drawer.
- **Services:** Live Rootless Compose preview & staging status + logs.

### 4. Remote Desktop CLI & Herdr Workflow
Point `df` at your remote host over Tailscale:
```bash
export DARKFACTORY_URL="https://<darkfactory-host>.<tailnet>.ts.net"

df task ready
df run --repo org/billing-api --task DF-101 --runner claude-max
df ls
df switch --run <run_id> --to gemini-ultra
df squash --run <run_id> --message "feat: implement idempotency keys"
df services
```
For raw terminal multiplexing from desktop:
```bash
herdr --remote ssh://eng-<you>@<darkfactory-host>
# or direct Tailscale SSH (triggers 12h IdP Check Mode MFA + tsrecorder audit):
ssh eng-<you>@<darkfactory-host>
```

---

## Part B: Hardened Remote Engineer Host Setup (Linux)

### 1. Cross-Compile Static Linux Binary
From your workstation (zero CGO required):
```bash
make build-linux
# Produces bin/df-linux-amd64 with the React PWA embedded via embed.FS
```

### 2. Provision Host & `tsrecorder` Audit VM (Terraform)
```bash
cd infra/terraform
cp terraform.tfvars.example terraform.tfvars
# Edit terraform.tfvars with your GCP project_id and sizing
terraform init
terraform plan
terraform apply
```
Both VMs launch with **zero public IPv4 addresses** and a `deny-all-ingress` VPC firewall rule.

### 3. Apply Tailscale Policy (Grants + Check Mode + Enforced `tsrecorder`)
1. Join both VMs to your tailnet (`tailscale up --ssh --advertise-tags=tag:darkfactory-host` on the host, and `tsrecorder` tagged `tag:tsrecorder`).
2. Merge [infra/tailscale/policy.hujson](../infra/tailscale/policy.hujson) into your Tailscale policy file (populating `group:engineers` with IdP logins).

### 4. Harden Host & Provision Per-Engineer UIDs (Ansible)
```bash
cd infra/ansible
cp inventory.example.ini inventory.ini
# Update inventory.ini and df_engineers in playbook.yml
ansible-playbook -i inventory.ini playbook.yml
```
This configures:
- `ufw default deny incoming` + allow `tailscale0` only
- `AllowAgentForwarding no`, `PasswordAuthentication no`, `PermitRootLogin no`
- Unprivileged `svc-dfd` running `dfd.service`
- Per-engineer `0700` Linux homes, `loginctl enable-linger`, `bwrap`, Rootless Podman/Docker, `herdr-core.service`, and `dfd-user.service`

### 5. Configure Branch-Scoped GitHub App & Tailscale Serve
1. Create a GitHub App with `Contents: Read & Write` and `Pull Requests: Read & Write` installed on approved repos, and protect `main` / `master` via GitHub branch protection.
2. Place the `.pem` key at `/etc/darkfactory/github-app.pem` (`chown svc-dfd:dfd-gateway && chmod 0600`) and set `app_id` and `installation_id` in `/etc/darkfactory/config.yaml`.
3. Expose `dfd` privately inside your tailnet (never Tailscale Funnel):
   ```bash
   sudo tailscale serve --bg http://127.0.0.1:8443
   ```

### 6. One-Time Per-Engineer OAuth Login (100% ToS-Compliant)
Each engineer connects once via Tailscale SSH as their own UID (`eng-<name>`) and authenticates their personal subscriptions inside their isolated `0700` home directory:
```bash
# Claude Pro Max (stored in ~/.claude, 0700, never mounted inside bwrap agent shells)
claude login

# Google AI Ultra (stored in ~/.gemini, 0700, never mounted inside bwrap agent shells)
agy auth login

# Start persistent user daemons
systemctl --user enable --now herdr-core dfd-user
```

---

## Part C: Phone Setup (iOS & Android)

1. Install **Tailscale** on your phone and sign in with your org IdP.
2. Open `https://<darkfactory-host>.<tailnet>.ts.net` in Safari (iOS) or Chrome (Android).
3. Tap **Share → Add to Home Screen** (iOS) or **Install App** (Android) to install darkfactory as a standalone native-feeling PWA.
4. Open the installed app and tap **Enable Mobile Push** to register for strictly redacted VAPID alerts (no code, diffs, or secrets ever transit APNs/FCM—tapping an alert opens the approval card directly over Tailscale).
5. *(Optional power-user escape hatch)* Install **Herdr Mobile** or **Blink Shell / Termius** with **Mosh** over Tailscale to attach directly to the same `herdr-core` / `tmux` sessions.
