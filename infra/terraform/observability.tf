resource "google_logging_project_bucket_config" "default" {
  project        = var.project_id
  location       = "global"
  bucket_id      = "_Default"
  retention_days = 30

  depends_on = [google_project_service.api["logging.googleapis.com"]]
}

resource "google_monitoring_notification_channel" "email" {
  count = var.alert_email != "" ? 1 : 0

  display_name = "slowo operator email"
  type         = "email"

  labels = {
    email_address = var.alert_email
  }

  depends_on = [google_project_service.api["monitoring.googleapis.com"]]
}

resource "google_monitoring_alert_policy" "cloud_run_5xx" {
  display_name          = "slowo-api Cloud Run 5xx responses"
  combiner              = "OR"
  notification_channels = var.alert_email != "" ? [google_monitoring_notification_channel.email[0].id] : []

  conditions {
    display_name = "Cloud Run returned 5xx responses"

    condition_threshold {
      filter          = "metric.type=\"run.googleapis.com/request_count\" AND resource.type=\"cloud_run_revision\" AND resource.labels.service_name=\"${google_cloud_run_v2_service.api.name}\" AND metric.labels.response_code_class=\"5xx\""
      comparison      = "COMPARISON_GT"
      threshold_value = 0
      duration        = "0s"

      aggregations {
        alignment_period     = "60s"
        per_series_aligner   = "ALIGN_DELTA"
        cross_series_reducer = "REDUCE_SUM"
      }

      trigger {
        count = 1
      }
    }
  }

  depends_on = [google_project_service.api["monitoring.googleapis.com"]]
}

resource "google_monitoring_alert_policy" "cloud_sql_disk" {
  display_name          = "slowo-pg18 Cloud SQL disk utilization above 80%"
  combiner              = "OR"
  notification_channels = var.alert_email != "" ? [google_monitoring_notification_channel.email[0].id] : []

  conditions {
    display_name = "Cloud SQL disk utilization above 80%"

    condition_threshold {
      filter          = "metric.type=\"cloudsql.googleapis.com/database/disk/utilization\" AND resource.type=\"cloudsql_database\" AND resource.labels.database_id=\"${var.project_id}:${google_sql_database_instance.main.name}\""
      comparison      = "COMPARISON_GT"
      threshold_value = 0.8
      duration        = "300s"

      aggregations {
        alignment_period   = "60s"
        per_series_aligner = "ALIGN_MEAN"
      }

      trigger {
        count = 1
      }
    }
  }

  depends_on = [google_project_service.api["monitoring.googleapis.com"]]
}

resource "google_billing_budget" "monthly" {
  billing_account = var.billing_account
  display_name    = "jak-tam-to-slowo monthly budget"

  budget_filter {
    projects = ["projects/${data.google_project.current.number}"]
  }

  amount {
    specified_amount {
      currency_code = "PLN"
      units         = tostring(var.monthly_budget_pln)
    }
  }

  threshold_rules {
    threshold_percent = 0.5
  }

  threshold_rules {
    threshold_percent = 0.9
  }

  threshold_rules {
    threshold_percent = 1.0
  }

  dynamic "all_updates_rule" {
    for_each = var.alert_email != "" ? [1] : []

    content {
      monitoring_notification_channels = [google_monitoring_notification_channel.email[0].id]
      disable_default_iam_recipients   = false
    }
  }

  depends_on = [google_project_service.api["billingbudgets.googleapis.com"]]
}
