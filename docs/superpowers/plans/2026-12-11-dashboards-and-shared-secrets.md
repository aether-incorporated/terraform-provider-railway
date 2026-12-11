# Implementation plan

Dashboards, sealed shared variables, and variable references can ship independently. The [design](../specs/2026-12-11-dashboards-and-shared-secrets-design.md) defines Terraform behavior. Use a disposable Railway environment for the API checks. Use synthetic values throughout.

## 1. Read environment dashboards

- [x] Add the query below to `internal/provider/data_source_observability_dashboards.graphql`. Bind `DisplayConfig` in `genqlient.yml` to `encoding/json.RawMessage` so decoding preserves the scalar's structure. Generate with `go run github.com/Khan/genqlient`.
- [x] Exercise the query against an empty environment and one with a metric widget, a log filter and a RailQL panel. Compare both IDs, query text and layout to the submitted fixture and verify Railway’s ordering behavior. Record sanitized fixtures and any missing fields. If the schema snapshot cannot describe a live type, update the relevant types from introspection and regenerate before exposing that type.
- [x] Add `internal/provider/data_source_observability_dashboards.go` and register it in `internal/provider/provider.go`. Use the existing configured GraphQL client. Require environment_id, iterate pageInfo.endCursor until hasNextPage is false, and return the structure in the design. Keep the environment ID as the data source identity.
- [x] In `internal/provider/data_source_observability_dashboards_test.go`, cover an empty connection, a second page, separate item and instance IDs, layout normalization, and a failure on page two. Assert the latter returns a diagnostic rather than a partial dashboard. Run `go test ./internal/provider -run ObservabilityDashboards`.
- [x] Add an HCL example under `examples/data-sources/railway_observability_dashboards/data-source.tf`. Run `go generate ./...` and verify the generated page describes the panel types actually observed.

```graphql
query getObservabilityDashboards($environmentId: String!, $after: String) {
  observabilityDashboards(environmentId: $environmentId, first: 100, after: $after) {
    edges { node {
      id revision
      items {
        id
        displayConfig
        dashboardItem {
          id name description type
          config { httpMetric logsFilter measurements projectUsageProperties query resourceIds visualization }
        }
      }
    } }
    pageInfo { endCursor hasNextPage }
  }
}
```

Implementation status: the provider reads RailQL query, visualization, layout, and dashboard revision using fields verified by public API introspection. Pagination, empty environments, metadata mapping, and partial failures have local tests. A live disposable environment round-tripped RailQL, log and metric widgets. Terraform state was checked against the submitted API fixtures; the browser UI was not part of this verification.

## 2. Establish the managed dashboard lifecycle

- [x] In a disposable environment, create two distinct widgets with explicit item and instance IDs. Read them back. Rename and reorder one, remove the other, and compare the resulting list, IDs, queries and layout. Supply the observed revision to the update mutation, verify the server rejects a stale revision, and block writes for widgets with monitors or unknown types. Repeat an identical update to test idempotence.
- [x] Exercise create with an existing dashboard and retry after a simulated lost response. Verify how to recover the intended identity. Record whether environment ownership is exclusive and whether concurrent UI edits can be detected. Do not retry an ambiguous create by issuing a second create.
- [x] After those checks pass, add `internal/provider/resource_observability_dashboard.{go,graphql}`, register the resource, and share the data source's read/flatten code. Check mutation booleans, refresh on success, import by environment and dashboard ID, and release state on destroy. If an unknown panel cannot be represented, return a diagnostic before any write.
- [x] Cover import, external edits, item reorder/removal, failed writes, and destroy retaining the dashboard in `internal/provider/resource_observability_dashboard_test.go`. Verify a stable second plan, isolation by environment, and retention after Terraform destroy. Include ownership and destroy semantics in the generated resource docs.

## 3. Prove shared-secret semantics and implement rotation

- [x] Use `getEnvironmentVariables` from `internal/provider/resource_variable.graphql` with a readable shared key and a same-named service key. Follow pagination and confirm the shared node has null serviceId. Seal the disposable shared key in Railway and repeat the query. Verify existence and isSealed without fetching its value.
- [x] Determine the shared write path from Railway's own operation or a disposable environment config diff. Exercise it through `environmentPatchCommit`; poll with `getEnvironmentPatch`. Verify create, rotate, delete and a same-named service key's survival. Record the exact sanitized patch shape in a wire-format test. The scalar alone cannot establish that shape.
- [x] Add the proven shared patch builder to `internal/railway/environment_config.go`; test exact create and delete JSON in `internal/railway/environment_config_test.go`. Reuse `commitAndWaitForEnvironmentPatch` and its staged-change guard. Keep secret payloads out of logs, commit messages and diagnostics.
- [x] Extend `internal/provider/resource_shared_variable.go` using the schema validators and write-only configuration access in `resource_variable.go`. Preserve the readable path and existing import format. Use scoped, paginated metadata for refresh/import; only confirmed absence removes state. Surface permission or patch failures.
- [x] Extend `internal/provider/resource_shared_variable_test.go` for readable state from older versions, duplicate names across scopes, readable-to-sealed, import at version 1, rotation at version 2, empty second plan, replacement on unseal, and external deletion. Assert the synthetic secret is absent from the saved plan and state. Verify previously staged changes remain untouched on a refused patch.
- [x] Add the write-only example under `examples/resources/railway_shared_variable/resource.tf`, regenerate docs, and run `go test ./...`. In the dedicated test workspace run `TF_ACC=1 go test ./internal/provider -run 'TestAcc(ObservabilityDashboard|SharedVariable)' -v -timeout 120m`. Inspect the actual tests executed and the remaining remote fixtures.

The [Railway CLI environment model](https://github.com/railwayapp/cli/blob/bcf14fbd06f761bcc0bf4778287a16b88ee316d1/src/controllers/config/environment.rs) defines the patch as a top-level `sharedVariables` map of nullable variable objects with `isSealed`. A wire-format unit test now covers the exact payload. Run `TF_ACC=1 go test ./internal/provider -run "^TestAccSharedVariableSealLifecycle$" -v` in the dedicated test workspace to repeat the successful live lifecycle check.

## 4. Expose variable reference strings

- [x] Add a computed `reference` string to the schemas and state models in `internal/provider/resource_variable.go` and `internal/provider/resource_shared_variable.go`. Use one formatter for the literal Railway expression. Add cases for `shared.SIGNING_KEY` and `postgres.POSTGRES_PASSWORD` that assert the exact strings in the design, including braces, case and Railway’s canonical whitespace.
- [x] Populate the shared reference from the key name. For service variables, reuse the service name returned by `getService` in `internal/provider/resource_service.graphql` where already available. On refresh, resolve the current owner name by service ID after confirming the variable exists. Propagate lookup failures as diagnostics. Cover create, update and post-import refresh on both readable and sealed service paths.
- [x] Extend `internal/provider/resource_variable_test.go` and `internal/provider/resource_shared_variable_test.go` with consumers that set `value` directly from each source's `.reference`. Check the unrendered value, import parity, and a stable second plan. Refresh state created before the attribute existed and assert zero Railway writes. Rotate a synthetic sealed source and check that its reference stays stable and the secret is absent from both resources' state.
- [x] Rename the owning service, refresh, and verify that the source reference updates and the consumer converges to the new expression. Exercise a Terraform-managed rename as well as an external rename. Record whether a subsequent plan is needed when Railway performs the rename after Terraform's planning refresh.
- [x] Add consumer examples under `examples/resources/railway_variable/resource.tf` and `examples/resources/railway_shared_variable/resource.tf`. Run `go generate ./...`, `go test ./...`, and the dedicated-workspace acceptance cases with `TF_ACC=1 go test ./internal/provider -run 'TestAcc(Variable|SharedVariable)' -v -timeout 120m`.

## Verification results

Railway returned the submitted RailQL query, visualization, widget IDs and layout. It rejected a second dashboard in the same environment and rejected a stale revision. Reordering the mutation input was insufficient to set display order, so the managed resource keys widgets by instance UUID and controls placement through layout coordinates. Mocked tests cover interrupted-create recovery, unknown widget types and attached monitors. Live Terraform tests cover import, updates, widget removal and release of ownership.

Both reference consumers passed with the canonical spellings `${{shared.KEY}}` and `${{service.KEY}}`. The external and Terraform-managed rename cases converged. The Terraform-managed rename produced an empty post-apply refresh plan. Shared-secret tests exercised readable-to-sealed conversion, rotation, import, replacement on unseal, external deletion and recreation, same-named service keys, and absence of the synthetic secret from saved-plan JSON and state. No test environments remained in the shared fixture project after verification.
