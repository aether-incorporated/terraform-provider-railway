package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/Khan/genqlient/graphql"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"testing"

	"github.com/aether-incorporated/terraform-provider-railway/internal/railway"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccSharedVariableResourceDefault(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: testAccSharedVariableResourceConfigDefault("1234567890"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckFixtureAttr("railway_shared_variable.test", "id", "{project}:{environment}:API_KEY"),
					resource.TestCheckResourceAttr("railway_variable.consumer", "value", "${{shared.API_KEY}}"),
					resource.TestCheckResourceAttr("railway_shared_variable.test", "reference", "${{shared.API_KEY}}"),
					resource.TestCheckResourceAttr("railway_shared_variable.test", "value", "1234567890"),
					resource.TestCheckResourceAttrPair("railway_shared_variable.test", "environment_id", "railway_environment.fixture", "id"),
					resource.TestCheckResourceAttrPair("railway_shared_variable.test", "project_id", "railway_environment.fixture", "project_id"),
				),
			},
			// ImportState testing
			{
				ResourceName:      "railway_shared_variable.test",
				ImportState:       true,
				ImportStateIdFunc: testAccFixtureImportStateId("{project}:{environment_name}:API_KEY"),
				ImportStateVerify: true,
			},
			// Update with default values
			{
				Config: testAccSharedVariableResourceConfigDefault("1234567890"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckFixtureAttr("railway_shared_variable.test", "id", "{project}:{environment}:API_KEY"),
					resource.TestCheckResourceAttr("railway_shared_variable.test", "name", "API_KEY"),
					resource.TestCheckResourceAttr("railway_shared_variable.test", "value", "1234567890"),
					resource.TestCheckResourceAttrPair("railway_shared_variable.test", "environment_id", "railway_environment.fixture", "id"),
					resource.TestCheckResourceAttrPair("railway_shared_variable.test", "project_id", "railway_environment.fixture", "project_id"),
				),
			},
			// Update and Read testing
			{
				Config: testAccSharedVariableResourceConfigDefault("nice"),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckFixtureAttr("railway_shared_variable.test", "id", "{project}:{environment}:API_KEY"),
					resource.TestCheckResourceAttr("railway_shared_variable.test", "name", "API_KEY"),
					resource.TestCheckResourceAttr("railway_shared_variable.test", "value", "nice"),
					resource.TestCheckResourceAttrPair("railway_shared_variable.test", "environment_id", "railway_environment.fixture", "id"),
					resource.TestCheckResourceAttrPair("railway_shared_variable.test", "project_id", "railway_environment.fixture", "project_id"),
				),
			},
			// ImportState testing
			{
				ResourceName:      "railway_shared_variable.test",
				ImportState:       true,
				ImportStateIdFunc: testAccFixtureImportStateId("{project}:{environment_name}:API_KEY"),
				ImportStateVerify: true,
			},
			// Delete testing automatically occurs in TestCase
		},
	})
}

func testAccSharedVariableResourceConfigDefault(value string) string {
	return testAccFixtureServiceConfig() + fmt.Sprintf(`
resource "railway_shared_variable" "test" {
  name = "API_KEY"
  value = "%s"
  environment_id = railway_environment.fixture.id
  project_id = railway_environment.fixture.project_id
}

resource "railway_variable" "consumer" {
  name = "SHARED_API_KEY"
  service_id = railway_service.fixture.id
  environment_id = railway_shared_variable.test.environment_id
  value = railway_shared_variable.test.reference
}
`, value)
}

// Exercise Railway's patch and metadata contract in a throwaway environment before
// exposing a write-only shared-variable argument.
func TestAccSharedVariableSealLifecycle(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) }, ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: testAccFixtureServiceConfig() + `
resource "railway_variable" "same_name" {
  environment_id = railway_environment.fixture.id
  service_id = railway_service.fixture.id
  name = "TF_ACC_SHARED_KEY"
  value = "service-fixture"
}
`,
			Check: func(state *terraform.State) error {
				ctx := context.Background()
				client := testAccClient()
				env := state.RootModule().Resources["railway_environment.fixture"].Primary.ID
				service := state.RootModule().Resources["railway_service.fixture"].Primary.ID
				const name = "TF_ACC_SHARED_KEY"
				for _, value := range []string{"fixture-one", "fixture-two"} {
					if err := commitAndWaitForEnvironmentPatch(ctx, client, env, railway.SealedSharedVariablePatch(name, value), "Test shared variable rotation"); err != nil {
						return err
					}
					sealed, err := sealedVariableExists(ctx, client, env, "", name)
					if err != nil {
						return err
					}
					if !sealed {
						return fmt.Errorf("shared key missing sealed metadata")
					}
					vars, err := getSharedVariables(ctx, client, testAccProjectId, env)
					if err != nil {
						return err
					}
					if vars.Variables[name] == value {
						return fmt.Errorf("shared lookup exposed the synthetic sealed value")
					}
				}
				if err := commitAndWaitForEnvironmentPatch(ctx, client, env, railway.DeleteSharedVariablePatch(name), "Test shared variable deletion"); err != nil {
					return err
				}
				cfg, err := getEnvironmentConfig(ctx, client, env)
				if err != nil {
					return err
				}
				if cfg.Environment.Config.SharedVariables[name] != nil {
					return fmt.Errorf("shared key still exists after deletion")
				}
				vars, err := getVariables(ctx, client, testAccProjectId, env, service)
				if err != nil {
					return err
				}
				if vars.Variables[name] != "service-fixture" {
					return fmt.Errorf("same-named service variable changed")
				}
				return nil
			},
		}},
	})
}

func TestAccSharedVariableWriteOnly(t *testing.T) {
	t.Setenv("TF_VAR_first_key", "synthetic-first-value")
	t.Setenv("TF_VAR_next_key", "synthetic-rotated-value")
	const addr = "railway_shared_variable.sealed"
	config := func(args string) string {
		return testAccFixtureConfig() + `
variable "first_key" {
 type = string
 sensitive = true
 ephemeral = true
}
variable "next_key" {
 type = string
 sensitive = true
 ephemeral = true
}
resource "railway_shared_variable" "sealed" {
  project_id = railway_environment.fixture.project_id
  environment_id = railway_environment.fixture.id
  name = "TF_ACC_SIGNING_KEY"
  ` + args + `
}
`
	}
	first := config("value_wo = var.first_key\nvalue_wo_version = 1")
	rotated := config("value_wo = var.next_key\nvalue_wo_version = 2")
	check := func(version string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(addr, "value_wo_version", version),
			resource.TestCheckResourceAttr(addr, "reference", "${{shared.TF_ACC_SIGNING_KEY}}"),
			resource.TestCheckNoResourceAttr(addr, "value"), resource.TestCheckNoResourceAttr(addr, "value_wo"),
		)
	}
	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) }, ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("value = \"readable\"")},
			{Config: first, Check: check("1")},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: testAccFixtureImportStateId("{project}:{environment_name}:TF_ACC_SIGNING_KEY")},
			{Config: rotated, Check: check("2"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{checkSharedSecretAbsent{}}}},
			{Config: rotated, PlanOnly: true},
			{Config: config("value = \"readable-again\""), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionReplace)}}},
			{Config: rotated, Check: func(state *terraform.State) error {
				raw, err := json.Marshal(state)
				if err != nil {
					return err
				}
				if bytes.Contains(raw, []byte("synthetic-rotated-value")) {
					return fmt.Errorf("sealed input persisted in Terraform state")
				}
				env := state.RootModule().Resources[addr].Primary.Attributes["environment_id"]
				return commitAndWaitForEnvironmentPatch(context.Background(), testAccClient(), env, railway.DeleteSharedVariablePatch("TF_ACC_SIGNING_KEY"), "Simulate shared variable deletion")
			}, ExpectNonEmptyPlan: true},
			{Config: rotated, Check: check("2")},
		},
	})
}

type checkSharedSecretAbsent struct{}

func (checkSharedSecretAbsent) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	raw, err := json.Marshal(req.Plan)
	if err != nil {
		resp.Error = err
		return
	}
	if bytes.Contains(raw, []byte("synthetic-rotated-value")) || bytes.Contains(raw, []byte("synthetic-first-value")) {
		resp.Error = fmt.Errorf("saved plan contains a write-only input")
	}
}

func TestSealedSharedVariableRejectsWrongProject(t *testing.T) {
	var client graphql.Client = environmentPatchClient{makeRequest: func(_ context.Context, req *graphql.Request, resp *graphql.Response) error {
		if req.OpName != "getEnvironment" {
			t.Fatalf("unexpected operation %s for mismatched project", req.OpName)
		}
		return json.Unmarshal([]byte(`{"environment":{"projectId":"another-project"}}`), resp.Data)
	}}
	r := SharedVariableResource{client: &client}
	data := SharedVariableResourceModel{ProjectId: types.StringValue("project"), EnvironmentId: types.StringValue("env")}
	for _, patch := range []railway.EnvironmentConfig{railway.SealedSharedVariablePatch("KEY", "synthetic"), railway.DeleteSharedVariablePatch("KEY")} {
		if err := r.applySealedPatch(context.Background(), &data, patch, "test"); err == nil {
			t.Fatal("expected project mismatch error")
		}
	}
}
