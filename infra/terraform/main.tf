data "google_project" "current" {
  project_id = var.project_id
}

resource "google_project_service" "api" {
  for_each = local.apis

  project                    = var.project_id
  service                    = each.key
  disable_on_destroy         = false
  disable_dependent_services = false
}

resource "google_artifact_registry_repository" "app" {
  location               = var.region
  repository_id          = "slowo"
  format                 = "DOCKER"
  description            = "Container images for the slowo Cloud Run service and migration job."
  labels                 = local.labels
  cleanup_policy_dry_run = false

  cleanup_policies {
    id     = "keep-recent"
    action = "KEEP"

    most_recent_versions {
      keep_count = 10
    }
  }

  cleanup_policies {
    id     = "delete-old"
    action = "DELETE"

    condition {
      older_than = "2592000s"
    }
  }

  depends_on = [google_project_service.api["artifactregistry.googleapis.com"]]
}

resource "google_secret_manager_secret" "apns_key" {
  secret_id = "apns-key"
  labels    = local.labels

  replication {
    auto {}
  }

  depends_on = [google_project_service.api["secretmanager.googleapis.com"]]
}
