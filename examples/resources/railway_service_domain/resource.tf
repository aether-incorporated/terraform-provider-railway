resource "railway_service_domain" "api" {
  subdomain      = "example-api"
  target_port    = 8080
  environment_id = railway_project.example.default_environment.id
  service_id     = railway_service.example.id
}
