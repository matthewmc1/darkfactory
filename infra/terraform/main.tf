provider "google" {
  project = var.project_id
  region  = var.region
  zone    = var.zone
}

locals {
  use_existing_vpc = var.existing_vpc_name != ""
  network_name     = local.use_existing_vpc ? var.existing_vpc_name : google_compute_network.darkfactory[0].name
  subnetwork_id    = local.use_existing_vpc ? "projects/${var.project_id}/regions/${var.region}/subnetworks/${var.existing_subnet_name}" : google_compute_subnetwork.darkfactory[0].id

  common_labels = {
    app         = "darkfactory"
    env         = var.environment
    environment = var.environment
    component   = "agent-host"
    cost_center = "platform"
    managed_by  = "terraform"
    repo        = "darkfactory"
  }

  obs_startup_script = <<-EOF
    #!/usr/bin/env bash
    set -euo pipefail
    mkdir -p /usr/local/bin /var/lib/darkfactory-obs
    if ! command -v tailscale >/dev/null 2>&1; then
      curl -fsSL https://tailscale.com/install.sh | sh || true
    fi
    cat >/etc/systemd/system/darkfactory-obs.service <<'UNIT'
    [Unit]
    Description=darkfactory SRE Observability & Incident Hub
    After=network-online.target tailscaled.service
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
    systemctl daemon-reload
    if [ -x /usr/local/bin/df ]; then
      systemctl enable --now darkfactory-obs.service || true
    fi
  EOF
}

resource "google_compute_network" "darkfactory" {
  count                   = local.use_existing_vpc ? 0 : 1
  name                    = "darkfactory-${var.environment}-vpc"
  auto_create_subnetworks = false
}

resource "google_compute_subnetwork" "darkfactory" {
  count                    = local.use_existing_vpc ? 0 : 1
  name                     = "darkfactory-${var.environment}-subnet"
  region                   = var.region
  network                  = google_compute_network.darkfactory[0].id
  ip_cidr_range            = "10.42.0.0/24"
  private_ip_google_access = true
}

# Zero public inbound access: all SSH, HTTPS (Tailscale Serve), and Mosh traffic runs over Tailscale WireGuard.
resource "google_compute_firewall" "deny_all_ingress" {
  count     = local.use_existing_vpc ? 0 : 1
  name      = "darkfactory-${var.environment}-deny-all-ingress"
  network   = google_compute_network.darkfactory[0].name
  direction = "INGRESS"
  priority  = 1000

  deny {
    protocol = "all"
  }

  source_ranges = ["0.0.0.0/0"]
}

# Scoped Identity-Aware Proxy SSH rule for zero-public-IP bootstrap & binary deploys onto darkfactory-obs.
resource "google_compute_firewall" "allow_iap_ssh_obs" {
  count     = var.enable_sre_obs_plane && var.enable_iap_ssh_firewall ? 1 : 0
  name      = "darkfactory-${var.environment}-allow-iap-ssh-obs"
  network   = local.network_name
  direction = "INGRESS"
  priority  = 900

  allow {
    protocol = "tcp"
    ports    = ["22"]
  }

  source_ranges = ["35.235.240.0/20"]
  target_tags   = ["darkfactory-obs"]
}

resource "google_compute_router" "nat_router" {
  count   = local.use_existing_vpc ? 0 : 1
  name    = "darkfactory-${var.environment}-router"
  region  = var.region
  network = google_compute_network.darkfactory[0].id
}

resource "google_compute_router_nat" "egress_nat" {
  count                              = local.use_existing_vpc ? 0 : 1
  name                               = "darkfactory-${var.environment}-nat"
  router                             = google_compute_router.nat_router[0].name
  region                             = var.region
  nat_ip_allocate_option             = "AUTO_ONLY"
  source_subnetwork_ip_ranges_to_nat = "ALL_SUBNETWORKS_ALL_IP_RANGES"
}

resource "google_service_account" "host" {
  count        = var.enable_agent_host ? 1 : 0
  account_id   = "sa-darkfactory-host"
  display_name = "darkfactory remote agent host identity"
}

resource "google_service_account" "recorder" {
  count        = var.enable_tsrecorder ? 1 : 0
  account_id   = "sa-darkfactory-recorder"
  display_name = "darkfactory Tailscale SSH tsrecorder identity"
}

resource "google_service_account" "obs" {
  count        = var.enable_sre_obs_plane ? 1 : 0
  account_id   = "sa-darkfactory-obs"
  display_name = "darkfactory SRE Observability & Incident Hub identity"
}

resource "google_compute_instance" "darkfactory_host" {
  count        = var.enable_agent_host ? 1 : 0
  name         = "darkfactory-${var.environment}-host-01"
  machine_type = var.host_machine_type
  zone         = var.zone
  tags         = ["darkfactory-host"]
  labels       = local.common_labels

  boot_disk {
    initialize_params {
      image = "ubuntu-os-cloud/ubuntu-2404-lts-amd64"
      size  = var.host_disk_gb
      type  = "pd-ssd"
    }
  }

  network_interface {
    subnetwork = local.subnetwork_id
    # Intentionally NO access_config block: zero public IPv4 address.
  }

  service_account {
    email  = google_service_account.host[0].email
    scopes = ["https://www.googleapis.com/auth/logging.write", "https://www.googleapis.com/auth/monitoring.write"]
  }

  shielded_instance_config {
    enable_secure_boot          = true
    enable_vtpm                 = true
    enable_integrity_monitoring = true
  }

  metadata = {
    enable-oslogin         = "FALSE"
    block-project-ssh-keys = "TRUE"
  }
}

resource "google_compute_instance" "tsrecorder" {
  count        = var.enable_tsrecorder ? 1 : 0
  name         = "darkfactory-${var.environment}-tsrecorder"
  machine_type = var.recorder_machine_type
  zone         = var.zone
  tags         = ["darkfactory-tsrecorder"]
  labels = merge(local.common_labels, {
    component = "ssh-recorder"
  })

  boot_disk {
    initialize_params {
      image = "ubuntu-os-cloud/ubuntu-2404-lts-amd64"
      size  = 100
      type  = "pd-balanced"
    }
  }

  network_interface {
    subnetwork = local.subnetwork_id
    # Intentionally NO access_config block: reached strictly over Tailscale mesh.
  }

  service_account {
    email  = google_service_account.recorder[0].email
    scopes = ["https://www.googleapis.com/auth/logging.write"]
  }

  shielded_instance_config {
    enable_secure_boot          = true
    enable_vtpm                 = true
    enable_integrity_monitoring = true
  }

  metadata = {
    enable-oslogin         = "FALSE"
    block-project-ssh-keys = "TRUE"
  }
}

# Stage 2: Dedicated SRE Observability & Incident Hub (reached over Tailscale by group:sre via tag:darkfactory-obs).
resource "google_compute_instance" "darkfactory_obs" {
  count        = var.enable_sre_obs_plane ? 1 : 0
  name         = "darkfactory-${var.environment}-obs-01"
  machine_type = var.obs_machine_type
  zone         = var.zone
  tags         = ["darkfactory-obs"]
  labels = merge(local.common_labels, {
    component = "sre-observability"
  })

  boot_disk {
    initialize_params {
      image = "ubuntu-os-cloud/ubuntu-2404-lts-amd64"
      size  = var.obs_disk_gb
      type  = "pd-balanced"
    }
  }

  network_interface {
    subnetwork = local.subnetwork_id
    # Intentionally NO access_config block: zero public IPv4 address.
  }

  service_account {
    email = google_service_account.obs[0].email
    scopes = [
      "https://www.googleapis.com/auth/logging.read",
      "https://www.googleapis.com/auth/logging.write",
      "https://www.googleapis.com/auth/monitoring.read",
      "https://www.googleapis.com/auth/monitoring.write",
    ]
  }

  shielded_instance_config {
    enable_secure_boot          = true
    enable_vtpm                 = true
    enable_integrity_monitoring = true
  }

  metadata_startup_script = local.obs_startup_script

  metadata = {
    enable-oslogin         = "TRUE"
    block-project-ssh-keys = "TRUE"
  }
}
