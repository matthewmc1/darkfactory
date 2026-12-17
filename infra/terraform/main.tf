provider "google" {
  project = var.project_id
  region  = var.region
  zone    = var.zone
}

locals {
  common_labels = {
    app         = "darkfactory"
    env         = var.environment
    environment = var.environment
    component   = "agent-host"
    cost_center = "platform"
    managed_by  = "terraform"
    repo        = "darkfactory"
  }
}

resource "google_compute_network" "darkfactory" {
  name                    = "darkfactory-${var.environment}-vpc"
  auto_create_subnetworks = false
}

resource "google_compute_subnetwork" "darkfactory" {
  name                     = "darkfactory-${var.environment}-subnet"
  region                   = var.region
  network                  = google_compute_network.darkfactory.id
  ip_cidr_range            = "10.42.0.0/24"
  private_ip_google_access = true
}

# Zero public inbound access: all SSH, HTTPS (Tailscale Serve), and Mosh traffic runs over Tailscale WireGuard.
resource "google_compute_firewall" "deny_all_ingress" {
  name      = "darkfactory-${var.environment}-deny-all-ingress"
  network   = google_compute_network.darkfactory.name
  direction = "INGRESS"
  priority  = 1000

  deny {
    protocol = "all"
  }

  source_ranges = ["0.0.0.0/0"]
}

resource "google_compute_router" "nat_router" {
  name    = "darkfactory-${var.environment}-router"
  region  = var.region
  network = google_compute_network.darkfactory.id
}

resource "google_compute_router_nat" "egress_nat" {
  name                               = "darkfactory-${var.environment}-nat"
  router                             = google_compute_router.nat_router.name
  region                             = var.region
  nat_ip_allocate_option             = "AUTO_ONLY"
  source_subnetwork_ip_ranges_to_nat = "ALL_SUBNETWORKS_ALL_IP_RANGES"
}

resource "google_service_account" "host" {
  account_id   = "sa-darkfactory-host"
  display_name = "darkfactory remote agent host identity"
}

resource "google_service_account" "recorder" {
  account_id   = "sa-darkfactory-recorder"
  display_name = "darkfactory Tailscale SSH tsrecorder identity"
}

resource "google_service_account" "obs" {
  count        = var.enable_sre_obs_plane ? 1 : 0
  account_id   = "sa-darkfactory-obs"
  display_name = "darkfactory Stage 2 SRE Observability & Incident Triage identity"
}

resource "google_compute_instance" "darkfactory_host" {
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
    subnetwork = google_compute_subnetwork.darkfactory.id
    # Intentionally NO access_config block: zero public IPv4 address.
  }

  service_account {
    email  = google_service_account.host.email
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
    subnetwork = google_compute_subnetwork.darkfactory.id
    # Intentionally NO access_config block: reached strictly over Tailscale mesh.
  }

  service_account {
    email  = google_service_account.recorder.email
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

# Stage 2: Dedicated SRE Observability & Incident Plane (reached over Tailscale by group:sre via tag:darkfactory-obs).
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
      size  = 150
      type  = "pd-balanced"
    }
  }

  network_interface {
    subnetwork = google_compute_subnetwork.darkfactory.id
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

  metadata = {
    enable-oslogin         = "FALSE"
    block-project-ssh-keys = "TRUE"
  }
}
