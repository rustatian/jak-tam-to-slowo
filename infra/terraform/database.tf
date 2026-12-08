# The slowo database is created via SQL with LOCALE_PROVIDER = 'builtin' and BUILTIN_LOCALE = 'C.UTF-8'
# because the Cloud SQL Admin API does not expose PostgreSQL builtin locale parameters.
resource "google_sql_database_instance" "main" {
  name                = "slowo-pg18"
  region              = var.region
  database_version    = "POSTGRES_18"
  deletion_protection = var.db_deletion_protection

  settings {
    tier                        = "db-f1-micro"
    edition                     = "ENTERPRISE"
    availability_type           = "ZONAL"
    disk_type                   = "PD_SSD"
    disk_size                   = 10
    disk_autoresize             = true
    disk_autoresize_limit       = 20
    deletion_protection_enabled = var.db_deletion_protection
    user_labels                 = local.labels

    ip_configuration {
      ipv4_enabled    = false
      private_network = google_compute_network.main.id
      ssl_mode        = "ENCRYPTED_ONLY"
    }

    database_flags {
      name  = "cloudsql.iam_authentication"
      value = "on"
    }

    backup_configuration {
      enabled                        = true
      start_time                     = "03:00"
      point_in_time_recovery_enabled = true
      transaction_log_retention_days = 7

      backup_retention_settings {
        retained_backups = 35
        retention_unit   = "COUNT"
      }
    }

    maintenance_window {
      day          = 7
      hour         = 4
      update_track = "stable"
    }
  }

  depends_on = [
    google_project_service.api["sqladmin.googleapis.com"],
    google_service_networking_connection.sql,
  ]
}

resource "google_sql_user" "migrate" {
  name     = local.migrate_sa_db_user
  instance = google_sql_database_instance.main.name
  type     = "CLOUD_IAM_SERVICE_ACCOUNT"
}

resource "google_sql_user" "api" {
  name     = local.api_sa_db_user
  instance = google_sql_database_instance.main.name
  type     = "CLOUD_IAM_SERVICE_ACCOUNT"
}
