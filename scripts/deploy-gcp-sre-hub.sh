#!/usr/bin/env bash
set -euo pipefail

# Build static Linux amd64 binary and deploy to the zero-public-IP GCP SRE Observability Hub via IAP SSH.
# Usage: scripts/deploy-gcp-sre-hub.sh <gcp-project-id> [zone] [vm-name]

PROJECT_ID="${1:?usage: $0 <gcp-project-id> [zone] [vm-name]}"
ZONE="${2:-europe-west4-a}"
VM_NAME="${3:-darkfactory-dev-obs-01}"

echo "==> Building static Linux amd64 binary (with embedded v0.10.0 PWA)..."
make build-linux

echo "==> Uploading bin/df-linux-amd64 to ${VM_NAME} (${PROJECT_ID}/${ZONE}) via IAP tunnel..."
gcloud compute scp \
  --project="${PROJECT_ID}" \
  --zone="${ZONE}" \
  --tunnel-through-iap \
  bin/df-linux-amd64 \
  "${VM_NAME}:/tmp/df-linux-amd64"

echo "==> Installing binary and restarting darkfactory-obs.service..."
gcloud compute ssh \
  --quiet \
  --project="${PROJECT_ID}" \
  --zone="${ZONE}" \
  --tunnel-through-iap \
  "${VM_NAME}" \
  --command='
    set -euo pipefail
    sudo install -m 0755 /tmp/df-linux-amd64 /usr/local/bin/df
    rm -f /tmp/df-linux-amd64
    sudo mkdir -p /var/lib/darkfactory-obs
    sudo tee /etc/systemd/system/darkfactory-obs.service >/dev/null <<UNIT
[Unit]
Description=darkfactory SRE Observability & Incident Hub
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/local/bin/df sre-hub --listen 0.0.0.0:8444 --lan --data-dir /var/lib/darkfactory-obs
Restart=always
RestartSec=5
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=/var/lib/darkfactory-obs

[Install]
WantedBy=multi-user.target
UNIT
    sudo systemctl daemon-reload
    sudo systemctl enable --now darkfactory-obs.service
    sudo systemctl restart darkfactory-obs.service
    sleep 2
    sudo systemctl is-active darkfactory-obs.service
    /usr/local/bin/df version
    curl -fsS http://127.0.0.1:8444/healthz
    echo ""
  '

echo "==> SRE Hub deployed cleanly!"
echo "    Optional: bind Tailscale for your SRE team (group:sre) over IAP SSH:"
echo "      gcloud compute ssh --project=${PROJECT_ID} --zone=${ZONE} --tunnel-through-iap ${VM_NAME} --command='sudo tailscale up --advertise-tags=tag:darkfactory-obs && sudo tailscale serve --bg http://127.0.0.1:8444'"
