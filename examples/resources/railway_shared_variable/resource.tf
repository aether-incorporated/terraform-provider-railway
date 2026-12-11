resource "railway_shared_variable" "example" {
  name           = "SENTRY_KEY"
  value          = "1234567890"
  project_id     = railway_project.example.id
  environment_id = railway_project.example.default_environment.id
}

resource "railway_variable" "consumer" {
  service_id     = railway_service.api.id
  environment_id = railway_shared_variable.example.environment_id
  name           = "SENTRY_KEY"
  value          = railway_shared_variable.example.reference
}

resource "railway_shared_variable" "signing_key" {
  project_id       = railway_project.example.id
  environment_id   = railway_project.example.default_environment.id
  name             = "SIGNING_KEY"
  value_wo         = var.signing_key
  value_wo_version = var.signing_key_version
}

variable "signing_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

variable "signing_key_version" {
  type = number
}
