package provider

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Khan/genqlient/graphql"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestReadObservabilityDashboards(t *testing.T) {
	upstream := errors.New("page unavailable")
	first := `{"observabilityDashboards":{"edges":[{"node":{"id":"z","revision":"rev1","items":[{"id":"instance","displayConfig":{"z":2, "a":1},"dashboardItem":{"id":"widget","name":"CPU","type":"RAILQL_ITEM","config":{"query":"metric railway.cpu.usage","visualization":"line"}}}]}}],"pageInfo":{"hasNextPage":true,"endCursor":"next"}}}`
	second := `{"observabilityDashboards":{"edges":[{"node":{"id":"a","items":[]}}],"pageInfo":{"hasNextPage":false}}}`
	for _, fail := range []bool{false, true} {
		calls := 0
		client := environmentPatchClient{makeRequest: func(_ context.Context, req *graphql.Request, resp *graphql.Response) error {
			input := req.Variables.(*__getObservabilityDashboardsInput)
			calls++
			if input.EnvironmentId != "env" || req.OpName != "getObservabilityDashboards" {
				t.Fatal(req.OpName, input)
			}
			if calls == 1 && input.After == nil {
				return json.Unmarshal([]byte(first), resp.Data)
			}
			if calls != 2 || input.After == nil || *input.After != "next" {
				t.Fatal("unexpected cursor", input.After)
			}
			if fail {
				return upstream
			}
			return json.Unmarshal([]byte(second), resp.Data)
		}}
		got, err := readObservabilityDashboards(context.Background(), client, "env")
		if fail {
			if !errors.Is(err, upstream) || got != nil {
				t.Fatalf("partial result %v, error %v", got, err)
			}
			continue
		}
		if err != nil || len(got) != 2 || got[0].ID != "a" || got[0].Items == nil {
			t.Fatalf("dashboards %v, error %v", got, err)
		}
		item := got[1].Items[0]
		var config map[string]any
		if err := json.Unmarshal([]byte(item.Config), &config); err != nil || config["query"] != "metric railway.cpu.usage" || config["visualization"] != "line" || got[1].Revision != "rev1" {
			t.Fatal("lost RailQL panel data", err)
		}
		if item.ID != "instance" || item.DashboardItemID != "widget" || item.Description != nil || item.DisplayConfig != `{"a":1,"z":2}` {
			t.Fatalf("widget %#v", item)
		}
	}
}

func TestObservabilityDashboardsTerraformState(t *testing.T) {
	ctx := context.Background()
	for _, fixture := range []string{
		`{"observabilityDashboards":{"edges":[]}}`,
		`{"observabilityDashboards":{"edges":[{"node":{"id":"a","items":[{"id":"instance","displayConfig":{},"dashboardItem":{"id":"widget","type":"SERVICE_LOGS_ITEM","config":{}}}]}}]}}`,
	} {
		d := observabilityDashboardsDataSource{client: environmentPatchClient{makeRequest: func(_ context.Context, _ *graphql.Request, resp *graphql.Response) error {
			return json.Unmarshal([]byte(fixture), resp.Data)
		}}}
		var schemaResp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
		planned := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
		if diags := planned.SetAttribute(ctx, path.Root("environment_id"), "env"); diags.HasError() {
			t.Fatal(diags)
		}
		req := datasource.ReadRequest{Config: tfsdk.Config{Raw: planned.Raw, Schema: schemaResp.Schema}}
		resp := datasource.ReadResponse{State: planned}
		d.Read(ctx, req, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		var boards []dashboardState
		if diags := resp.State.GetAttribute(ctx, path.Root("dashboards"), &boards); diags.HasError() || boards == nil {
			t.Fatalf("boards %v, diagnostics %v", boards, diags)
		}
	}
}

func TestAccObservabilityDashboards(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) }, ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: testAccFixtureConfig() + `
data "railway_observability_dashboards" "fixture" {
  environment_id = railway_environment.fixture.id
}
`,
			Check: resource.TestCheckResourceAttrPair("data.railway_observability_dashboards.fixture", "id", "railway_environment.fixture", "id"),
		}},
	})
}
