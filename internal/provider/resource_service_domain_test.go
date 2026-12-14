package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccServiceDomainResourceDefault(t *testing.T) {
	useAcceptanceService(t)
	// Railway subdomains are global, so each run claims fresh ones.
	subdomain := "tf-acc-" + acctest.RandString(8)
	secondSubdomain := subdomain + "-2"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: testAccServiceDomainResourceConfigDefault(subdomain, "target_port = 8080"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("railway_service_domain.test", "id", uuidRegex()),
					resource.TestCheckResourceAttr("railway_service_domain.test", "subdomain", subdomain),
					resource.TestCheckResourceAttr("railway_service_domain.test", "target_port", "8080"),
					resource.TestCheckResourceAttr("railway_service_domain.test", "environment_id", accService.environmentID),
					resource.TestCheckResourceAttr("railway_service_domain.test", "service_id", accService.serviceID),
					resource.TestCheckResourceAttr("railway_service_domain.test", "project_id", testAccProjectId),
					resource.TestCheckResourceAttr("railway_service_domain.test", "domain", subdomain+".up.railway.app"),
					resource.TestCheckResourceAttr("railway_service_domain.test", "suffix", "up.railway.app"),
				),
			},
			// ImportState testing
			{
				ResourceName:      "railway_service_domain.test",
				ImportState:       true,
				ImportStateIdFunc: accService.importID("{service}:{environment_name}:" + subdomain + ".up.railway.app"),
				ImportStateVerify: true,
			},
			// Clear the explicit port.
			{
				Config: testAccServiceDomainResourceConfigDefault(subdomain, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("railway_service_domain.test", "target_port"),
					resource.TestMatchResourceAttr("railway_service_domain.test", "id", uuidRegex()),
					resource.TestCheckResourceAttr("railway_service_domain.test", "subdomain", subdomain),
					resource.TestCheckResourceAttr("railway_service_domain.test", "environment_id", accService.environmentID),
					resource.TestCheckResourceAttr("railway_service_domain.test", "service_id", accService.serviceID),
					resource.TestCheckResourceAttr("railway_service_domain.test", "project_id", testAccProjectId),
					resource.TestCheckResourceAttr("railway_service_domain.test", "domain", subdomain+".up.railway.app"),
					resource.TestCheckResourceAttr("railway_service_domain.test", "suffix", "up.railway.app"),
				),
			},
			// Update with default values
			{
				Config: testAccServiceDomainResourceConfigDefault(secondSubdomain, "target_port = 9090"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("railway_service_domain.test", "id", uuidRegex()),
					resource.TestCheckResourceAttr("railway_service_domain.test", "subdomain", secondSubdomain),
					resource.TestCheckResourceAttr("railway_service_domain.test", "environment_id", accService.environmentID),
					resource.TestCheckResourceAttr("railway_service_domain.test", "service_id", accService.serviceID),
					resource.TestCheckResourceAttr("railway_service_domain.test", "project_id", testAccProjectId),
					resource.TestCheckResourceAttr("railway_service_domain.test", "domain", secondSubdomain+".up.railway.app"),
					resource.TestCheckResourceAttr("railway_service_domain.test", "suffix", "up.railway.app"),
				),
			},
			// ImportState testing
			{
				ResourceName:      "railway_service_domain.test",
				ImportState:       true,
				ImportStateIdFunc: accService.importID("{service}:{environment_name}:" + secondSubdomain + ".up.railway.app"),
				ImportStateVerify: true,
			},
			// Delete testing automatically occurs in TestCase
		},
	})
}

func TestAccServiceDomainResourceExternalDeletion(t *testing.T) {
	useAcceptanceService(t)
	subdomain := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	config := testAccServiceDomainResourceConfigDefault(subdomain, "")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             config,
				ExpectNonEmptyPlan: true,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("railway_service_domain.test", "id", uuidRegex()),
					testAccDeleteServiceDomain,
				),
			},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("railway_service_domain.test", "id", uuidRegex()),
					resource.TestCheckResourceAttr("railway_service_domain.test", "subdomain", subdomain),
				),
			},
		},
	})
}

func testAccDeleteServiceDomain(state *terraform.State) error {
	domain, ok := state.RootModule().Resources["railway_service_domain.test"]
	if !ok {
		return fmt.Errorf("service domain resource is missing from state")
	}
	_, err := deleteServiceDomain(context.Background(), testAccClient(), domain.Primary.ID)
	return err
}

func testAccServiceDomainResourceConfigDefault(name, portConfig string) string {
	return testAccFixtureServiceConfig() + fmt.Sprintf(`
resource "railway_service_domain" "test" {
  subdomain = "%s"
  %s
  environment_id = local.environment_id
  service_id = local.service_id
}
`, name, portConfig)
}
