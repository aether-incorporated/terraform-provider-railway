package provider

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Khan/genqlient/graphql"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testAccProtoV6ProviderFactories are used to instantiate a provider during
// acceptance testing. The factory function will be invoked for every Terraform
// CLI command executed to create a provider server to which the CLI can
// reattach.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"railway": providerserver.NewProtocol6WithError(New("test")()),
}

var (
	testAccWorkspaceId = os.Getenv("RAILWAY_TEST_WORKSPACE_ID")
	testAccProjectId   = os.Getenv("RAILWAY_TEST_PROJECT_ID")

	// Fixed for the whole run, because every test step re-renders its configuration and a
	// changing name would replace the environment between steps. Random across runs, so an
	// environment left behind by an interrupted run never collides with the next one.
	testAccFixtureEnvironmentName = "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlpha)
)

func testAccPreCheck(t *testing.T) {
	for _, name := range []string{"RAILWAY_TOKEN", "RAILWAY_TEST_WORKSPACE_ID", "RAILWAY_TEST_PROJECT_ID"} {
		if os.Getenv(name) == "" {
			t.Fatalf("%s must be set for acceptance tests", name)
		}
	}
}

// testAccFixtureConfig declares a throwaway environment in the shared project.
func testAccFixtureConfig() string {
	return fmt.Sprintf(`
resource "railway_environment" "fixture" {
  name       = "%s"
  project_id = "%s"
}
`, testAccFixtureEnvironmentName, testAccProjectId)
}

// Attachment tests run serially and own only the child resource under test.
type acceptanceService struct {
	name          string
	environmentID string
	serviceID     string
	err           error
}

var accService = acceptanceService{name: "tf-acc-service-" + acctest.RandString(10)}

func useAcceptanceService(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC to run Railway acceptance tests")
	}
	testAccPreCheck(t)
	if accService.serviceID == "" && accService.err == nil {
		accService.err = accService.create()
	}
	if accService.err != nil {
		t.Fatal(accService.err)
	}
}

func (f *acceptanceService) create() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client := testAccClient()
	env, err := retryWhileRateLimited(ctx, sleepWithContext, func() (*createEnvironmentResponse, error) {
		return createEnvironment(ctx, client, EnvironmentCreateInput{ProjectId: testAccProjectId, Name: f.name, SkipInitialDeploys: true})
	})
	if err != nil {
		return fmt.Errorf("create fixture environment: %w", err)
	}
	f.environmentID = env.EnvironmentCreate.Id
	service, err := createService(ctx, client, ServiceCreateInput{ProjectId: testAccProjectId, EnvironmentId: &f.environmentID, Name: f.name})
	if err != nil {
		return fmt.Errorf("create fixture service: %w", err)
	}
	f.serviceID = service.ServiceCreate.Id
	return nil
}

func TestMain(m *testing.M) {
	code := m.Run()
	client := testAccClient()
	if accService.serviceID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		result, err := deleteService(ctx, client, accService.serviceID)
		cancel()
		if err != nil || !result.ServiceDelete {
			fmt.Fprintf(os.Stderr, "failed to delete acceptance service %s: %v\n", accService.serviceID, err)
			code = 1
		}
	}
	if accService.environmentID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		result, err := deleteEnvironment(ctx, client, accService.environmentID)
		cancel()
		if err != nil || !result.EnvironmentDelete {
			fmt.Fprintf(os.Stderr, "failed to delete acceptance environment %s: %v\n", accService.environmentID, err)
			code = 1
		}
	}
	os.Exit(code)
}

func testAccFixtureServiceConfig() string {
	return fmt.Sprintf(`
locals {
  project_id = %q
  environment_id = %q
  service_id = %q
}
`, testAccProjectId, accService.environmentID, accService.serviceID)
}

func (f acceptanceService) expand(template string) string {
	return strings.NewReplacer("{project}", testAccProjectId, "{environment_name}", f.name,
		"{environment}", f.environmentID, "{service}", f.serviceID).Replace(template)
}

func (f acceptanceService) importID(template string) resource.ImportStateIdFunc {
	return func(*terraform.State) (string, error) { return f.expand(template), nil }
}

func (f acceptanceService) checkAttr(name, key, template string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttr(name, key, f.expand(template))
}

// Expand import IDs for tests that manage their own environment in Terraform.
func fillFixtureTemplate(state *terraform.State, template string) (string, error) {
	environment, ok := state.RootModule().Resources["railway_environment.fixture"]
	if !ok {
		return "", fmt.Errorf("fixture environment is missing from state")
	}

	replacer := strings.NewReplacer(
		"{project}", environment.Primary.Attributes["project_id"],
		"{environment_name}", environment.Primary.Attributes["name"],
		"{environment}", environment.Primary.ID,
	)
	return replacer.Replace(template), nil
}

func testAccFixtureImportStateId(template string) resource.ImportStateIdFunc {
	return func(state *terraform.State) (string, error) {
		return fillFixtureTemplate(state, template)
	}
}

func testAccClient() graphql.Client {
	httpClient := http.Client{
		Transport: &authedTransport{
			token:   os.Getenv("RAILWAY_TOKEN"),
			wrapped: http.DefaultTransport,
		},
	}
	return graphql.NewClient("https://backboard.railway.app/graphql/v2?source=terraform_provider_railway", &httpClient)
}
