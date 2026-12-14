## Requirements

- [Terraform](https://www.terraform.io/downloads.html) >= 1.0
- [Go](https://golang.org/doc/install) >= 1.23

## Building The Provider

1. Clone the repository
1. Enter the repository directory
1. Build the provider using the Go `install` command:

```shell
go install
```

## Adding Dependencies

This provider uses [Go modules](https://github.com/golang/go/wiki/Modules).
Please see the Go documentation for the most up to date information about using Go modules.

To add a new dependency `github.com/author/dependency` to your Terraform provider:

```shell
go get github.com/author/dependency
go mod tidy
```

Then commit the changes to `go.mod` and `go.sum`.

## Generating

To generate or update documentation and GraphQL client, run `go generate`.

## Testing

In order to run the full suite of Acceptance tests, run `make testacc`.

*Note:* Acceptance tests create real resources, and often cost money to run.

Run acceptance tests against a dedicated Railway workspace with one shared test project. The domain, TCP proxy, shared-variable consumer, and variable-collection tests create one uniquely named service and environment per test run and reuse them sequentially. Each test still creates, imports, and destroys its own resources as applicable. The test binary removes the shared service and environment on exit, including after test failures. An interrupted process can leave resources named `tf-acc-*` behind.

Tests that exercise project, service, or environment lifecycles create their own fixtures. Railway's daily service creation quota and its limit of one new project per workspace every 30 seconds still apply. Set the following variables to select the test workspace and project.

| Variable                    | Value                                                               |
| --------------------------- | ------------------------------------------------------------------- |
| `RAILWAY_TOKEN`             | A token for the test workspace. A workspace-scoped token is safest. |
| `RAILWAY_TEST_WORKSPACE_ID` | The test workspace's id                                             |
| `RAILWAY_TEST_PROJECT_ID`   | The shared project's id                                             |

In CI, `RAILWAY_TOKEN` is a repository secret and the two ids are repository variables. Without the secret, the acceptance tests are skipped and only the unit tests run.

```shell
make testacc
```
