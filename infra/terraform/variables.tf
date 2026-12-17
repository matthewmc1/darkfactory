variable "project_id" {
  description = "GCP project ID where darkfactory resources are provisioned."
  type        = string
}

variable "region" {
  description = "GCP region (default europe-west4 for EU data residency)."
  type        = string
  default     = "europe-west4"
}

variable "zone" {
  description = "GCP zone inside the target region."
  type        = string
  default     = "europe-west4-a"
}

variable "environment" {
  description = "Environment label (e.g. dev, ops)."
  type        = string
  default     = "ops"
}

variable "existing_vpc_name" {
  description = "Optional existing VPC network name to attach VMs to (avoids creating a duplicate VPC/Cloud NAT)."
  type        = string
  default     = ""
}

variable "existing_subnet_name" {
  description = "Optional existing subnetwork name inside existing_vpc_name."
  type        = string
  default     = ""
}

variable "enable_agent_host" {
  description = "Provision the heavy remote Linux agent host VM (set false when running agents on a local/dedicated Mac)."
  type        = bool
  default     = true
}

variable "enable_tsrecorder" {
  description = "Provision the dedicated Tailscale SSH tsrecorder VM."
  type        = bool
  default     = true
}

variable "host_machine_type" {
  description = "Compute Engine machine type for the shared darkfactory agent host (when enable_agent_host = true)."
  type        = string
  default     = "e2-medium"
}

variable "host_disk_gb" {
  description = "Persistent SSD boot disk size in GB for the remote agent host."
  type        = number
  default     = 100
}

variable "recorder_machine_type" {
  description = "Lightweight Compute Engine machine type for the dedicated Tailscale SSH tsrecorder node."
  type        = string
  default     = "e2-small"
}

variable "enable_sre_obs_plane" {
  description = "Provision the dedicated Stage 2 SRE Observability & Incident Hub VM (tag:darkfactory-obs)."
  type        = bool
  default     = true
}

variable "obs_machine_type" {
  description = "Compute Engine machine type for the dedicated GCP SRE Observability Hub."
  type        = string
  default     = "e2-small"
}

variable "obs_disk_gb" {
  description = "Persistent boot disk size in GB for the SRE Observability Hub."
  type        = number
  default     = 50
}

variable "enable_iap_ssh_firewall" {
  description = "Allow zero-public-IP Identity-Aware Proxy SSH (35.235.240.0/20) to darkfactory-obs for bootstrap deploys."
  type        = bool
  default     = true
}
