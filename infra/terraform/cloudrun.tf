resource "google_cloud_run_v2_service" "api" {
  name                = "slowo-api"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_ALL"
  deletion_protection = false
  labels              = local.labels

  template {
    execution_environment = "EXECUTION_ENVIRONMENT_GEN2"
    service_account       = google_service_account.api.email
    timeout               = "300s"

    scaling {
      min_instance_count = 0
      max_instance_count = 3
    }

    vpc_access {
      egress = "PRIVATE_RANGES_ONLY"

      network_interfaces {
        network    = google_compute_network.main.id
        subnetwork = google_compute_subnetwork.run.id
      }
    }

    containers {
      image = var.container_image

      ports {
        container_port = 8080
      }

      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
        cpu_idle          = true
        startup_cpu_boost = true
      }

      env {
        name  = "CLOUDSQL_INSTANCE"
        value = google_sql_database_instance.main.connection_name
      }

      env {
        name  = "CLOUDSQL_USER"
        value = local.api_sa_db_user
      }

      env {
        name  = "CLOUDSQL_DATABASE"
        value = var.database_name
      }

      env {
        name  = "VERTEX_PROJECT"
        value = var.project_id
      }

      env {
        name  = "VERTEX_LOCATION"
        value = var.vertex_location
      }

      env {
        name  = "VERTEX_MODEL"
        value = var.vertex_model
      }

      env {
        name  = "APNS_KEY_ID"
        value = var.apns_key_id
      }

      env {
        name  = "APNS_TEAM_ID"
        value = var.apns_team_id
      }

      env {
        name  = "APNS_TOPIC"
        value = var.apns_topic
      }

      env {
        name = "APNS_PRIVATE_KEY"

        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.apns_key.secret_id
            version = "latest"
          }
        }
      }

      startup_probe {
        initial_delay_seconds = 0
        timeout_seconds       = 3
        period_seconds        = 1
        failure_threshold     = 20

        http_get {
          path = "/ready"
          port = 8080
        }
      }

      liveness_probe {
        initial_delay_seconds = 10
        timeout_seconds       = 5
        period_seconds        = 30
        failure_threshold     = 3

        http_get {
          path = "/live"
          port = 8080
        }
      }
    }
  }

  lifecycle {
    ignore_changes = [
      template[0].containers[0].image,
      client,
      client_version,
    ]
  }

  depends_on = [
    google_project_service.api["run.googleapis.com"],
    google_secret_manager_secret_iam_member.api_apns_key,
    google_project_iam_member.api_cloudsql_client,
    google_project_iam_member.api_cloudsql_user,
    google_project_iam_member.api_vertex_user,
    google_sql_user.api,
  ]
}

# Authenticated API routes require session Bearer tokens checked in Go; Cloud Run accepts public TLS ingress.
resource "google_cloud_run_v2_service_iam_member" "public" {
  project  = google_cloud_run_v2_service.api.project
  location = google_cloud_run_v2_service.api.location
  name     = google_cloud_run_v2_service.api.name
  role     = "roles/run.invoker"
  member   = "allUsers"
}

resource "google_cloud_run_v2_job" "migrate" {
  name                = "slowo-migrate"
  location            = var.region
  deletion_protection = false
  labels              = local.labels

  template {
    task_count = 1

    template {
      execution_environment = "EXECUTION_ENVIRONMENT_GEN2"
      service_account       = google_service_account.migrate.email
      timeout               = "300s"
      max_retries           = 1

      vpc_access {
        egress = "PRIVATE_RANGES_ONLY"

        network_interfaces {
          network    = google_compute_network.main.id
          subnetwork = google_compute_subnetwork.run.id
        }
      }

      containers {
        image   = var.container_image
        command = ["/srv/migrate"]

        resources {
          limits = {
            cpu    = "1"
            memory = "512Mi"
          }
        }

        env {
          name  = "CLOUDSQL_INSTANCE"
          value = google_sql_database_instance.main.connection_name
        }

        env {
          name  = "CLOUDSQL_USER"
          value = local.migrate_sa_db_user
        }

        env {
          name  = "CLOUDSQL_DATABASE"
          value = var.database_name
        }

        env {
          name  = "CLOUDSQL_APP_ROLE"
          value = local.api_sa_db_user
        }
      }
    }
  }

  lifecycle {
    ignore_changes = [
      template[0].template[0].containers[0].image,
      client,
      client_version,
    ]
  }

  depends_on = [
    google_project_service.api["run.googleapis.com"],
    google_project_iam_member.migrate_cloudsql_client,
    google_project_iam_member.migrate_cloudsql_user,
    google_sql_user.migrate,
  ]
}
