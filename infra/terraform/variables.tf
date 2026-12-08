variable "project_id" {
  description = "GCP project ID where the darkfactory host and tsrecorder VM are provisioned."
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

variable "host_machine_type" {
  description = "Compute Engine machine type for the shared darkfactory agent host."
  type        = string
  default     = "n2-standard-16"
}

variable "host_disk_gb" {
  description = "NVMe / SSD persistent boot disk size in GB for isolated worktrees and Rootless container layers."
  type        = number
  default     = 500
}

variable "recorder_machine_type" {
  description = "Lightweight Compute Engine machine type for the dedicated Tailscale SSH tsrecorder node."
  type        = string
  default     = "e2-small"
}
