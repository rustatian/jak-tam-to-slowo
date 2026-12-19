variable "alert_email" {
  description = "Optional email address for Cloud Monitoring and billing alerts."
  type        = string
  default     = ""
}

variable "apns_key_id" {
  description = "Apple Push Notification service 10-character key identifier."
  type        = string
  default     = "CA6R75YP9Y"
}

variable "apns_team_id" {
  description = "Apple Developer 10-character team identifier for APNs."
  type        = string
  default     = "TBPK9C57CU"
}

variable "apns_topic" {
  description = "APNs bundle identifier topic for push notifications."
  type        = string
  default     = "me.rustatian.slowo"
}

variable "billing_account" {
  description = "Google Cloud Billing account ID linked to the project."
  type        = string
  default     = "01D972-69650B-05A959"
}

variable "container_image" {
  description = "Container image URI used when provisioning Cloud Run initially."
  type        = string
  default     = "europe-west4-docker.pkg.dev/jak-tam-to-slowo/slowo/app:latest"
}

variable "database_name" {
  description = "PostgreSQL database name used by the application and migrations."
  type        = string
  default     = "slowo"
}

variable "db_deletion_protection" {
  description = "Whether Terraform and Cloud SQL protect the database instance from deletion."
  type        = bool
  default     = true
}

variable "github_repository" {
  description = "GitHub repository allowed to deploy via Workload Identity Federation."
  type        = string
  default     = "rustatian/jak-tam-to-slowo"
}

variable "github_repository_id" {
  description = "Immutable GitHub numeric repository ID enforced by the Workload Identity Federation condition."
  type        = string
  default     = "1426008841"
}

variable "monthly_budget_pln" {
  description = "Monthly Cloud Billing budget alert amount in PLN."
  type        = number
  default     = 100

  validation {
    condition     = var.monthly_budget_pln > 0 && floor(var.monthly_budget_pln) == var.monthly_budget_pln
    error_message = "Monthly budget must be a positive whole number in PLN."
  }
}

variable "project_id" {
  description = "Google Cloud project ID."
  type        = string
  default     = "jak-tam-to-slowo"
}

variable "region" {
  description = "Google Cloud region for Cloud Run, Cloud SQL, VPC, and Artifact Registry."
  type        = string
  default     = "europe-west4"
}

variable "vertex_location" {
  description = "Vertex AI endpoint location for AI grading, drafts, and grammar checks."
  type        = string
  default     = "global"

  validation {
    condition     = length(trimspace(var.vertex_location)) > 0
    error_message = "Vertex AI location must not be empty."
  }
}

variable "vertex_model" {
  description = "Vertex AI Gemini model ID for drafts, grammar checks, and review grading."
  type        = string
  default     = "gemini-helium"

  validation {
    condition     = length(trimspace(var.vertex_model)) > 0
    error_message = "Vertex AI model ID must not be empty."
  }
}
