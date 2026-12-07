output "artifact_registry_repository" {
  description = "Full Artifact Registry repository URI for container images."
  value       = google_artifact_registry_repository.app.registry_uri
}

output "cloud_run_service_url" {
  description = "Default run.app URL of the Cloud Run API service."
  value       = google_cloud_run_v2_service.api.uri
}

output "cloudsql_connection_name" {
  description = "Cloud SQL instance connection name for Private IP IAM connections."
  value       = google_sql_database_instance.main.connection_name
}

output "deploy_service_account_email" {
  description = "Email of the service account used by GitHub Actions deploys."
  value       = google_service_account.deploy.email
}

output "workload_identity_provider" {
  description = "Workload Identity Provider resource name for GitHub Actions OIDC."
  value       = google_iam_workload_identity_pool_provider.github.name
}
