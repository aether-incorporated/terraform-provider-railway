package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestTcpProxyDomainInState(t *testing.T) {
	for _, domain := range []string{"example.proxy.rlwy.net.", "example.proxy.rlwy.net"} {
		var data TcpProxyResourceModel
		data.setProxy(TCPProxy{Domain: domain})
		if got := data.Domain.ValueString(); got != "example.proxy.rlwy.net" {
			t.Errorf("domain %q produced %q", domain, got)
		}
	}
}

func TestAccTcpProxyResourceDefault(t *testing.T) {
	useAcceptanceService(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: testAccTcpProxyResourceConfigDefault(6379),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("railway_tcp_proxy.test", "id", uuidRegex()),
					resource.TestCheckResourceAttr("railway_tcp_proxy.test", "application_port", "6379"),
					resource.TestCheckResourceAttr("railway_tcp_proxy.test", "environment_id", accService.environmentID),
					resource.TestCheckResourceAttr("railway_tcp_proxy.test", "service_id", accService.serviceID),
					resource.TestCheckResourceAttrSet("railway_tcp_proxy.test", "proxy_port"),
					resource.TestCheckResourceAttrSet("railway_tcp_proxy.test", "domain"),
				),
			},
			// ImportState testing
			{
				ResourceName:      "railway_tcp_proxy.test",
				ImportState:       true,
				ImportStateIdFunc: tcpProxyImportIdFunc,
				ImportStateVerify: true,
			},
			// Update with default values
			{
				Config: testAccTcpProxyResourceConfigDefault(6379),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("railway_tcp_proxy.test", "id", uuidRegex()),
					resource.TestCheckResourceAttr("railway_tcp_proxy.test", "application_port", "6379"),
					resource.TestCheckResourceAttr("railway_tcp_proxy.test", "environment_id", accService.environmentID),
					resource.TestCheckResourceAttr("railway_tcp_proxy.test", "service_id", accService.serviceID),
					resource.TestCheckResourceAttrSet("railway_tcp_proxy.test", "proxy_port"),
					resource.TestCheckResourceAttrSet("railway_tcp_proxy.test", "domain"),
				),
			},
			// Delete testing automatically occurs in TestCase
		},
	})
}

func testAccTcpProxyResourceConfigDefault(port int) string {
	return testAccFixtureServiceConfig() + fmt.Sprintf(`
resource "railway_tcp_proxy" "test" {
  application_port = "%d"
  environment_id = local.environment_id
  service_id = local.service_id
}
`, port)
}

func tcpProxyImportIdFunc(state *terraform.State) (string, error) {
	rawState, ok := state.RootModule().Resources["railway_tcp_proxy.test"]

	if !ok {
		return "", fmt.Errorf("Resource Not found")
	}

	return fmt.Sprintf("%s:%s:%s", rawState.Primary.Attributes["service_id"], rawState.Primary.Attributes["environment_id"], rawState.Primary.Attributes["id"]), nil
}
