package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Khan/genqlient/graphql"
	"github.com/google/uuid"
	framework "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccObservabilityDashboardLifecycle(t *testing.T) {
	const addr = "railway_observability_dashboard.test"
	first, second, firstWidget, secondWidget := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	widget := func(id, widget, name string, x int) string {
		return fmt.Sprintf(`"%s" = {
 dashboard_item_id="%s"
 name="%s"
 type="RAILQL_ITEM"
 config_json=jsonencode({query="logs{level=error}",visualization="rows"})
 display_config_json=jsonencode({x=%d,y=0,w=4,h=3})
 }`, id, widget, name, x)
	}
	config := func(items string) string {
		return testAccFixtureConfig() + fmt.Sprintf(`
resource "railway_observability_dashboard" "test" {
 environment_id = railway_environment.fixture.id
 items={%s}
}`, items)
	}
	initial := config(widget(first, firstWidget, "Errors", 0) + "\n" + widget(second, secondWidget, "Other errors", 4))
	changed := config(widget(first, firstWidget, "Recent errors", 2))
	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) }, ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: initial, Check: resource.TestCheckResourceAttr(addr, "items.%", "2")},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: func(state *terraform.State) (string, error) {
				m := state.RootModule().Resources[addr].Primary
				return m.Attributes["environment_id"] + ":" + m.ID, nil
			}},
			{Config: changed, Check: resource.ComposeAggregateTestCheckFunc(resource.TestCheckResourceAttr(addr, "items.%", "1"), resource.TestCheckResourceAttr(addr, "items."+first+".name", "Recent errors"))},
			{Config: changed, PlanOnly: true},
			{Config: testAccFixtureConfig() + `
data "railway_observability_dashboards" "retained" {
 environment_id = railway_environment.fixture.id
}`},
			{Config: testAccFixtureConfig() + `
data "railway_observability_dashboards" "retained" {
 environment_id = railway_environment.fixture.id
}`, Check: resource.TestCheckResourceAttr("data.railway_observability_dashboards.retained", "dashboards.0.items.0.name", "Recent errors")},
		},
	})
}

func TestDashboardUpdatePreservesUnmanagedState(t *testing.T) {
	ctx := context.Background()
	const instanceID = "358e9dbf-74c3-4034-8012-f3b7258212ed"
	const widgetID = "adbcb686-9305-43ad-abb1-1f93dab301b8"
	for _, tc := range []struct{ name, revision, typ, monitors string }{
		{"stale revision", "changed", "RAILQL_ITEM", "[]"},
		{"attached monitor", "original", "RAILQL_ITEM", `[{"id":"monitor"}]`},
		{"unknown widget type", "original", "FUTURE_ITEM", "[]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := observabilityDashboardResource{client: environmentPatchClient{makeRequest: func(_ context.Context, req *graphql.Request, resp *graphql.Response) error {
				if req.OpName != "getObservabilityDashboards" {
					t.Fatalf("unexpected operation %s", req.OpName)
				}
				return json.Unmarshal([]byte(fmt.Sprintf(`{"observabilityDashboards":{"edges":[{"node":{"id":"board","revision":%q,"items":[{"id":%q,"displayConfig":{},"dashboardItem":{"id":%q,"type":%q,"monitors":%s,"config":{}}}]}}]}}`, tc.revision, instanceID, widgetID, tc.typ, tc.monitors)), resp.Data)
			}}}
			var schemaResp framework.SchemaResponse
			r.Schema(ctx, framework.SchemaRequest{}, &schemaResp)
			m := managedDashboard{ID: types.StringValue("board"), Revision: types.StringValue("original"), EnvironmentID: "env", Items: map[string]managedWidget{instanceID: {WidgetID: widgetID, Name: "changed", Type: "RAILQL_ITEM", Config: "{}", Display: "{}"}}}
			state := tfsdk.State{Schema: schemaResp.Schema}
			if diags := state.Set(ctx, m); diags.HasError() {
				t.Fatal(diags)
			}
			resp := framework.UpdateResponse{State: state}
			r.Update(ctx, framework.UpdateRequest{State: state, Plan: tfsdk.Plan{Schema: schemaResp.Schema, Raw: state.Raw}}, &resp)
			if !resp.Diagnostics.HasError() {
				t.Fatal("expected update to stop before mutation")
			}
		})
	}
}

func TestDashboardCreateRecoversOnlyMatchingDashboard(t *testing.T) {
	ctx := context.Background()
	const instanceID = "358e9dbf-74c3-4034-8012-f3b7258212ed"
	const widgetID = "adbcb686-9305-43ad-abb1-1f93dab301b8"
	for _, existingName := range []string{"Errors", "Other dashboard"} {
		r := observabilityDashboardResource{client: environmentPatchClient{makeRequest: func(_ context.Context, req *graphql.Request, resp *graphql.Response) error {
			if req.OpName != "getObservabilityDashboards" {
				t.Fatalf("retried create for existing dashboard: %s", req.OpName)
			}
			return json.Unmarshal([]byte(fmt.Sprintf(`{"observabilityDashboards":{"edges":[{"node":{"id":"board","revision":"rev","items":[{"id":%q,"displayConfig":{"x":1},"dashboardItem":{"id":%q,"name":%q,"type":"RAILQL_ITEM","config":{"query":"logs{}","visualization":"rows"}}}]}}]}}`, instanceID, widgetID, existingName)), resp.Data)
		}}}
		var schemaResp framework.SchemaResponse
		r.Schema(ctx, framework.SchemaRequest{}, &schemaResp)
		plan := tfsdk.Plan{Schema: schemaResp.Schema}
		m := managedDashboard{ID: types.StringUnknown(), Revision: types.StringUnknown(), EnvironmentID: "env", Items: map[string]managedWidget{
			instanceID: {WidgetID: widgetID, Name: "Errors", Type: "RAILQL_ITEM", Config: `{"query":"logs{}","visualization":"rows"}`, Display: `{"x":1}`},
		}}
		if diags := plan.Set(ctx, m); diags.HasError() {
			t.Fatal(diags)
		}
		resp := framework.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Create(ctx, framework.CreateRequest{Plan: plan}, &resp)
		if resp.Diagnostics.HasError() != (existingName != "Errors") {
			t.Fatal(resp.Diagnostics)
		}
		if existingName == "Errors" {
			var got managedDashboard
			if diags := resp.State.Get(ctx, &got); diags.HasError() || got.ID.ValueString() != "board" {
				t.Fatal("failed to recover dashboard identity", diags)
			}
		}
	}
}

func TestDashboardJSONNumberReadback(t *testing.T) {
	planned := `{"grid":[1.0,9.007199254740993e15]}`
	if got := preserveDashboardJSON(planned, `{"grid":[1,9007199254740993]}`, false); got != planned {
		t.Fatalf("equivalent numbers changed the configured layout: %s", got)
	}
	changed := `{"grid":[1,9007199254740992]}`
	if got := preserveDashboardJSON(planned, changed, false); got != changed {
		t.Fatalf("lost a layout change above float64 integer precision: %s", got)
	}
}
