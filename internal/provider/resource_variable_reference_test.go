package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Khan/genqlient/graphql"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestSealedVariableRefreshesReferenceFromMetadata(t *testing.T) {
	ctx := context.Background()
	serviceName := "postgres"
	var client graphql.Client = environmentPatchClient{makeRequest: func(_ context.Context, req *graphql.Request, resp *graphql.Response) error {
		switch req.OpName {
		case "getService":
			return json.Unmarshal([]byte(fmt.Sprintf(`{"service":{"id":"svc","name":%q,"projectId":"project"}}`, serviceName)), resp.Data)
		case "getEnvironmentVariables":
			return json.Unmarshal([]byte(`{"environment":{"variables":{"edges":[{"node":{"name":"DB_KEY","serviceId":"svc","isSealed":true}}],"pageInfo":{"hasNextPage":false}}}}`), resp.Data)
		default:
			return fmt.Errorf("unexpected operation while refreshing a sealed variable: %s", req.OpName)
		}
	}}
	r := VariableResource{client: &client}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema}
	prior := VariableResourceModel{Id: types.StringValue("svc:env:DB_KEY"), ServiceId: types.StringValue("svc"), EnvironmentId: types.StringValue("env"), ProjectId: types.StringValue("project"), Name: types.StringValue("DB_KEY"), ValueWriteOnlyVersion: types.Int64Value(1)}
	if diags := state.Set(ctx, prior); diags.HasError() {
		t.Fatal(diags)
	}
	for _, name := range []string{"postgres", "postgres-renamed"} {
		serviceName = name
		resp := resource.ReadResponse{State: state}
		r.Read(ctx, resource.ReadRequest{State: state}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		var got VariableResourceModel
		if diags := resp.State.Get(ctx, &got); diags.HasError() {
			t.Fatal(diags)
		}
		if got.Reference.ValueString() != "${{ "+name+".DB_KEY }}" || !got.Value.IsNull() || !got.ValueWriteOnly.IsNull() {
			t.Fatal("incorrect reference or secret state")
		}
		state = resp.State
	}
}
