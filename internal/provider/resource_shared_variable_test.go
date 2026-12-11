package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/aether-incorporated/terraform-provider-railway/internal/railway"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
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
					resource.TestCheckResourceAttr("railway_variable.consumer", "value", "${{ shared.API_KEY }}"),
					resource.TestCheckResourceAttr("railway_shared_variable.test", "reference", "${{ shared.API_KEY }}"),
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
