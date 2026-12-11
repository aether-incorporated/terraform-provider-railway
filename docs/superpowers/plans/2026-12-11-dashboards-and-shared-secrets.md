# Implementation plan

The two tracks can ship independently. The [design](../specs/2026-12-11-dashboards-and-shared-secrets-design.md) defines Terraform behavior. Use a disposable Railway environment for the API checks. Use synthetic values throughout.

## 1. Read environment dashboards

- [ ] Add the query below to `internal/provider/data_source_observability_dashboards.graphql`. Bind `DisplayConfig` in `genqlient.yml` to `encoding/json.RawMessage` so decoding preserves the scalar's structure. Generate with `go run github.com/Khan/genqlient`.
- [ ] Exercise the query against an empty environment and one with a metric widget, a log filter and a RailQL panel. Compare both IDs, order, query text and layout with the UI. Record sanitized fixtures and any missing fields. If the schema snapshot cannot describe a live type, update the relevant types from introspection and regenerate before exposing that type.
- [ ] Add `internal/provider/data_source_observability_dashboards.go` and register it in `internal/provider/provider.go`. Use the existing configured GraphQL client. Require environment_id, iterate pageInfo.endCursor until hasNextPage is false, and return the structure in the design. Keep the environment ID as the data source identity.
- [ ] In `internal/provider/data_source_observability_dashboards_test.go`, cover an empty connection, a second page, separate item and instance IDs, layout normalization, and a failure on page two. Assert the latter returns a diagnostic rather than a partial dashboard. Run `go test ./internal/provider -run ObservabilityDashboards`.
- [ ] Add an HCL example under `examples/data-sources/railway_observability_dashboards/data-source.tf`. Run `go generate ./...` and verify the generated page describes the panel types actually observed.

```graphql
query getObservabilityDashboards($environmentId: String!, $after: String) {
  observabilityDashboards(environmentId: $environmentId, first: 100, after: $after) {
    edges { node {
      id
      items {
        id
        displayConfig
        dashboardItem {
          id name description type
          config { logsFilter measurements projectUsageProperties resourceIds }
        }
      }
    } }
    pageInfo { endCursor hasNextPage }
  }
}
```

## 2. Establish the managed dashboard lifecycle

- [ ] In a disposable environment, create two distinct widgets with explicit item and instance IDs. Read them back. Rename and reorder one, remove the other, and compare the resulting list, IDs, queries and layout. Check whether monitors or UI-only panel fields survive. Repeat an identical update to test idempotence.
- [ ] Exercise create with an existing dashboard and retry after a simulated lost response. Verify how to recover the intended identity. Record whether environment ownership is exclusive and whether concurrent UI edits can be detected. Do not retry an ambiguous create by issuing a second create.
- [ ] After those checks pass, add `internal/provider/resource_observability_dashboard.{go,graphql}`, register the resource, and share the data source's read/flatten code. Check mutation booleans, refresh on success, import by environment and dashboard ID, and release state on destroy. If an unknown panel cannot be represented, return a diagnostic before any write.
- [ ] Cover import, external edits, item reorder/removal, failed writes, and destroy retaining the dashboard in `internal/provider/resource_observability_dashboard_test.go`. Verify a stable second plan and preservation of an unrelated dashboard. Include ownership and destroy semantics in the generated resource docs.

## 3. Prove shared-secret semantics and implement rotation

- [ ] Use `getEnvironmentVariables` from `internal/provider/resource_variable.graphql` with a readable shared key and a same-named service key. Follow pagination and confirm the shared node has null serviceId. Seal the disposable shared key in Railway and repeat the query. Verify existence and isSealed without fetching its value.
- [ ] Determine the shared write path from Railway's own operation or a disposable environment config diff. Exercise it through `environmentPatchCommit`; poll with `getEnvironmentPatch`. Verify create, rotate, delete and a same-named service key's survival. Record the exact sanitized patch shape in a wire-format test. The scalar alone cannot establish that shape.
- [ ] Add the proven shared patch builder to `internal/railway/environment_config.go`; test exact create and delete JSON in `internal/railway/environment_config_test.go`. Reuse `commitAndWaitForEnvironmentPatch` and its staged-change guard. Keep secret payloads out of logs, commit messages and diagnostics.
- [ ] Extend `internal/provider/resource_shared_variable.go` using the schema validators and write-only configuration access in `resource_variable.go`. Preserve the readable path and existing import format. Use scoped, paginated metadata for refresh/import; only confirmed absence removes state. Surface permission or patch failures.
- [ ] Extend `internal/provider/resource_shared_variable_test.go` for readable state from older versions, duplicate names across scopes, readable-to-sealed, import at version 1, rotation at version 2, empty second plan, replacement on unseal, and external deletion. Assert the synthetic secret is absent from the saved plan and state. Verify previously staged changes remain untouched on a refused patch.
- [ ] Add the write-only example under `examples/resources/railway_shared_variable/resource.tf`, regenerate docs, and run `go test ./...`. In the dedicated test workspace run `TF_ACC=1 go test ./internal/provider -run 'TestAcc(ObservabilityDashboard|SharedVariable)' -v -timeout 120m`. Inspect the actual tests executed and the remaining remote fixtures.
