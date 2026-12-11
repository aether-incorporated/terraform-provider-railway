data "railway_observability_dashboards" "production" {
  environment_id = railway_project.example.default_environment.id
}
