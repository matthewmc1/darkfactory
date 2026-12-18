output "darkfactory_host_name" {
  value = var.enable_agent_host ? google_compute_instance.darkfactory_host[0].name : ""
}

output "darkfactory_host_internal_ip" {
  value = var.enable_agent_host ? google_compute_instance.darkfactory_host[0].network_interface[0].network_ip : ""
}

output "tsrecorder_name" {
  value = var.enable_tsrecorder ? google_compute_instance.tsrecorder[0].name : ""
}

output "tsrecorder_internal_ip" {
  value = var.enable_tsrecorder ? google_compute_instance.tsrecorder[0].network_interface[0].network_ip : ""
}

output "darkfactory_obs_name" {
  value = var.enable_sre_obs_plane ? google_compute_instance.darkfactory_obs[0].name : ""
}

output "darkfactory_obs_internal_ip" {
  value = var.enable_sre_obs_plane ? google_compute_instance.darkfactory_obs[0].network_interface[0].network_ip : ""
}
