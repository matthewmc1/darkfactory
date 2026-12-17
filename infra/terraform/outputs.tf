output "darkfactory_host_name" {
  value = google_compute_instance.darkfactory_host.name
}

output "darkfactory_host_internal_ip" {
  value = google_compute_instance.darkfactory_host.network_interface[0].network_ip
}

output "tsrecorder_name" {
  value = google_compute_instance.tsrecorder.name
}

output "tsrecorder_internal_ip" {
  value = google_compute_instance.tsrecorder.network_interface[0].network_ip
}

output "darkfactory_obs_name" {
  value = var.enable_sre_obs_plane ? google_compute_instance.darkfactory_obs[0].name : ""
}

output "darkfactory_obs_internal_ip" {
  value = var.enable_sre_obs_plane ? google_compute_instance.darkfactory_obs[0].network_interface[0].network_ip : ""
}
