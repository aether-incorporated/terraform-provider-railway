# Environment dashboards, sealed shared variables, and variable references

## Environment dashboards

An operator should be able to inspect a Railway environment's dashboard in Terraform, then adopt a dashboard deliberately. Ship the read path first. The checked-in schema returns a connection of dashboards for an environment, so preserve zero, one, or multiple matches.

```hcl
data "railway_observability_dashboards" "production" {
  environment_id = railway_project.api.default_environment.id
}
```

Return a computed list of dashboards with their Railway IDs and items. Sort dashboards by ID for stable state. Preserve item order and expose both the instance ID and the nested dashboard item ID. Each item carries its name, description, type, configuration and display configuration. Preserve nullable fields and normalize the display JSON to avoid formatting-only changes. Read errors must surface as diagnostics. An empty environment produces an empty list.

The dashboard schema includes `RAILQL_ITEM`, with query and visualization strings, and treats layout (`DisplayConfig`) as an opaque scalar. Railway returns a dashboard revision and accepts it on update. Before claiming modern panel support, read an environment containing a known RailQL query and compare its content, visualization and layout with the UI. Document any fields the public API omits. A dashboard containing an unsupported panel must never go through a lossy read-modify-write cycle.

**Managed dashboard proposal.** Adopt an existing dashboard by environment and dashboard ID. Manage its complete ordered list of items, with explicit ownership of additions, edits and removals. Create and update return booleans. Creation requires a demonstrably unambiguous way to retrieve the created ID, including retry after a response is lost. Verify whether update replaces the whole list and whether item IDs are client-assigned. The schema provides reset-to-default and no dashboard delete mutation. Proposed destroy semantics are to release Terraform ownership and retain the remote dashboard. Document these semantics before enabling writes. If identity or full-fidelity writes cannot be demonstrated, ship the data source alone.

References: [checked-in GraphQL types and inputs](../../../schema.graphql), [Railway dashboards](https://docs.railway.com/observability), [RailQL panels](https://docs.railway.com/observability/railql/explorer-and-dashboards).

## Sealed shared variables

Extend the existing shared-variable resource with the interface used for sealed service variables. Existing readable configurations and import IDs keep working.

```hcl
resource "railway_shared_variable" "signing_key" {
  project_id       = railway_project.api.id
  environment_id   = railway_project.api.default_environment.id
  name             = "SIGNING_KEY"
  value_wo         = var.signing_key
  value_wo_version = 1
}
```

Exactly one of readable `value` and write-only `value_wo` is required. A sealed value requires a positive version. Use Terraform 1.11+ for write-only input. Obtain the secret from configuration at write time. Keep only the identity and version as secret-related state. A version change rotates the secret. Refresh checks metadata by environment, shared scope and name. Distinguish a missing key, readable key, sealed key and failed request. Import a sealed key at version 1. Converting a readable key to sealed can update in place once verified. Returning to readable mode requires replacement. Historic Terraform state may still contain a previously readable value.

The existing shared mutation omits serviceId. Its input has no sealing flag. The service resource seals through an environment patch under a service ID. The shared patch path is undocumented by the checked-in opaque EnvironmentConfig scalar. Prove create, rotate and delete for a disposable shared key while a same-named service key remains intact. Verify metadata exposes the shared key after sealing. If either condition fails, hold this feature. A readable write is never a fallback for a failed seal.

**Variable collections.** Keep the first change scoped to individual shared keys. Existing collections manage multiple readable service variables and determine membership from returned values. Mixing sealed and readable entries needs separate rules for metadata-based membership, per-key rotation, and partial batch failure. Individual sealed service variables already cover the immediate use case.

References: [service variable lifecycle](../../../internal/provider/resource_variable.go), [shared variable lifecycle](../../../internal/provider/resource_shared_variable.go), [patch helpers](../../../internal/railway/environment_config.go), [Railway variable semantics](https://docs.railway.com/variables#sealed-variables).

## Reference a variable from another service

Expose a computed, non-sensitive string named `reference` on both individual variable resources. A consumer assigns it to its existing `value` argument. Terraform tracks the dependency and sends the literal Railway expression. Railway resolves it in the consumer's environment. Keep the source and consumer in the same project and environment when the intent is to consume that specific source.

| Terraform expression | Example string sent to Railway |
| --- | --- |
| `railway_shared_variable.signing_key.reference` | `${{ shared.SIGNING_KEY }}` |
| `railway_variable.postgres_password.reference` | `${{ postgres.POSTGRES_PASSWORD }}` |

```hcl
resource "railway_variable" "api_db_password" {
  service_id     = railway_service.api.id
  environment_id = railway_variable.postgres_password.environment_id
  name           = "DB_PASSWORD"
  value          = railway_variable.postgres_password.reference
}
```

Build the expression from the Railway variable name and either the literal namespace `shared` or the owning service's current Railway name. Preserve spelling and case. A reference can be computed for a sealed source using metadata alone. Rotation leaves the expression unchanged. After a service rename, refresh must expose the new name so a subsequent plan can reconcile consumers. Import and refresh of existing state must populate the attribute without writing to Railway. This feature can ship independently of sealed shared-variable support.

[Railway reference syntax](https://docs.railway.com/variables#reference-variables)
