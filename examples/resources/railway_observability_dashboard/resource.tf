resource "railway_observability_dashboard" "production" {
  environment_id = railway_project.example.default_environment.id
  items = {
    "f8319cdd-30c3-46f6-9567-87b0fc228311" = {
      dashboard_item_id = "f497298b-abec-4d7f-92e3-e52b7efd9b7a"
      name              = "Application errors"
      type              = "RAILQL_ITEM"
      config_json = jsonencode({
        query         = "logs{level=error}"
        visualization = "rows"
      })
      display_config_json = jsonencode({ x = 0, y = 0, w = 4, h = 3 })
    }
  }
}
