package provider

import (
	"context"
	"fmt"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"strings"

	"github.com/Khan/genqlient/graphql"
	"github.com/aether-incorporated/terraform-provider-railway/internal/railway"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var _ resource.Resource = &SharedVariableResource{}
var _ resource.ResourceWithImportState = &SharedVariableResource{}

func NewSharedVariableResource() resource.Resource {
	return &SharedVariableResource{}
}

type SharedVariableResource struct {
	client *graphql.Client
}

type SharedVariableResourceModel struct {
	ValueWriteOnly        types.String `tfsdk:"value_wo"`
	ValueWriteOnlyVersion types.Int64  `tfsdk:"value_wo_version"`
	Reference             types.String `tfsdk:"reference"`
	Id                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Value                 types.String `tfsdk:"value"`
	EnvironmentId         types.String `tfsdk:"environment_id"`
	ProjectId             types.String `tfsdk:"project_id"`
}

func (r *SharedVariableResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_shared_variable"
}

func (r *SharedVariableResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A variable shared within one Railway environment. Configure `value` for a readable variable, or `value_wo` and `value_wo_version` for a sealed variable. Changes can redeploy services that reference it.",
		Attributes: map[string]schema.Attribute{
			"reference": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Railway reference expression for this variable. Assign it to a variable's `value` in the same project and environment.",
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "Identifier of the variable.",
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the variable.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.UTF8LengthAtLeast(1),
				},
			},
			"value":            variableValueAttribute(),
			"value_wo":         variableWriteOnlyAttribute(),
			"value_wo_version": variableVersionAttribute(),
			"environment_id": schema.StringAttribute{
				MarkdownDescription: "Identifier of the environment the variable belongs to.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidRegex(), "must be an id"),
				},
			},
			"project_id": schema.StringAttribute{
				MarkdownDescription: "Identifier of the project the variable belongs to.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidRegex(), "must be an id"),
				},
			},
		},
	}
}

func (r *SharedVariableResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	// Prevent panic if the provider has not been configured.
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*graphql.Client)

	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *graphql.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)

		return
	}

	r.client = client
}

func (r *SharedVariableResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data *SharedVariableResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.write(ctx, data, req.Config, types.Int64Null())...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *SharedVariableResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data *SharedVariableResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.checkEnvironmentProject(ctx, data); err != nil {
		resp.Diagnostics.AddError("Unable to verify shared variable scope", err.Error())
		return
	}
	found, sealed, err := lookupVariableSeal(ctx, *r.client, data.EnvironmentId.ValueString(), "", data.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read shared variable metadata", err.Error())
		return
	}
	if sealed {
		if data.ValueWriteOnlyVersion.IsNull() {
			data.ValueWriteOnlyVersion = types.Int64Value(1)
		}
		data.Value = types.StringNull()
		data.setIdentity()
		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
		return
	}
	if !data.ValueWriteOnlyVersion.IsNull() && !found {
		resp.State.RemoveResource(ctx)
		return
	}
	if !data.ValueWriteOnlyVersion.IsNull() {
		resp.Diagnostics.AddError("Shared variable is readable in Railway", "The previously sealed key was replaced outside Terraform. Reimport it to adopt its current state.")
		return
	}
	exists, err := getSharedVariable(ctx, *r.client, data.ProjectId.ValueString(), data.EnvironmentId.ValueString(), data.Name.ValueString(), data)

	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read shared variable, got error: %s", err))
		return
	}

	if !exists {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *SharedVariableResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data *SharedVariableResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	var previousVersion types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("value_wo_version"), &previousVersion)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.write(ctx, data, req.Config, previousVersion)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *SharedVariableResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data *SharedVariableResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if !data.ValueWriteOnlyVersion.IsNull() {
		if err := r.applySealedPatch(ctx, data, railway.DeleteSharedVariablePatch(data.Name.ValueString()), "Delete Terraform sealed shared variable"); err != nil {
			resp.Diagnostics.AddError("Unable to delete sealed shared variable", err.Error())
		}
		return
	}
	input := VariableDeleteInput{
		Name:          data.Name.ValueString(),
		EnvironmentId: data.EnvironmentId.ValueString(),
		ProjectId:     data.ProjectId.ValueString(),
	}

	result, err := deleteVariable(ctx, *r.client, input)

	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete shared variable, got error: %s", err))
		return
	}

	if !result.VariableDelete {
		resp.Diagnostics.AddError("Unable to delete shared variable", "Railway declined the deletion.")
		return
	}
	tflog.Trace(ctx, "deleted a shared variable")
}

func (r *SharedVariableResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, ":")

	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		resp.Diagnostics.AddError(
			"Unexpected Import Identifier",
			fmt.Sprintf("Expected import identifier with format: project_id:environment_name:name. Got: %q", req.ID),
		)

		return
	}

	environmentId, err := findEnvironment(ctx, *r.client, parts[0], parts[1])

	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read environment, got error: %s", err))
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), parts[2])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_id"), environmentId)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
}

func getSharedVariable(ctx context.Context, client graphql.Client, projectId string, environmentId string, name string, data *SharedVariableResourceModel) (bool, error) {
	response, err := getSharedVariables(ctx, client, projectId, environmentId)

	if err != nil {
		return false, err
	}

	if value, ok := response.Variables[name]; ok {
		data.Id = types.StringValue(fmt.Sprintf("%s:%s:%s", projectId, environmentId, name))
		data.Name = types.StringValue(name)
		data.Reference = variableReference("shared", name)
		data.Value = types.StringValue(fmt.Sprintf("%v", value))
		data.ProjectId = types.StringValue(projectId)
		data.EnvironmentId = types.StringValue(environmentId)
		return true, nil
	}

	return false, nil
}

func (m *SharedVariableResourceModel) setIdentity() {
	m.Id = types.StringValue(variableID(m.ProjectId.ValueString(), m.EnvironmentId.ValueString(), m.Name.ValueString()))
	m.Reference = variableReference("shared", m.Name.ValueString())
}

func (r *SharedVariableResource) write(ctx context.Context, data *SharedVariableResourceModel, config tfsdk.Config, previousVersion types.Int64) diag.Diagnostics {
	var diags diag.Diagnostics
	if data.ValueWriteOnlyVersion.IsNull() {
		if err := r.writeReadable(ctx, data); err != nil {
			diags.AddError("Unable to write shared variable", err.Error())
		}
		return diags
	}
	data.setIdentity()
	if data.ValueWriteOnlyVersion.Equal(previousVersion) {
		return diags
	}
	var secret types.String
	diags.Append(config.GetAttribute(ctx, path.Root("value_wo"), &secret)...)
	if diags.HasError() {
		return diags
	}
	patch := railway.SealedSharedVariablePatch(data.Name.ValueString(), secret.ValueString())
	if err := r.applySealedPatch(ctx, data, patch, "Manage Terraform sealed shared variable"); err != nil {
		diags.AddError("Unable to apply sealed shared variable", err.Error())
	}
	return diags
}

func (r *SharedVariableResource) writeReadable(ctx context.Context, data *SharedVariableResourceModel) error {
	result, err := upsertVariable(ctx, *r.client, VariableUpsertInput{Name: data.Name.ValueString(), Value: data.Value.ValueString(), EnvironmentId: data.EnvironmentId.ValueString(), ProjectId: data.ProjectId.ValueString()})
	if err != nil {
		return err
	}
	if !result.VariableUpsert {
		return fmt.Errorf("Railway declined the shared variable update")
	}
	exists, err := getSharedVariable(ctx, *r.client, data.ProjectId.ValueString(), data.EnvironmentId.ValueString(), data.Name.ValueString(), data)
	if err == nil && !exists {
		return fmt.Errorf("Railway did not return the shared variable after writing it")
	}
	return err
}

func (r *SharedVariableResource) checkEnvironmentProject(ctx context.Context, data *SharedVariableResourceModel) error {
	environment, err := getEnvironment(ctx, *r.client, data.EnvironmentId.ValueString())
	if err != nil {
		return err
	}
	if environment.Environment.ProjectId != data.ProjectId.ValueString() {
		return fmt.Errorf("the environment does not belong to the configured project")
	}
	return nil
}

func (r *SharedVariableResource) applySealedPatch(ctx context.Context, data *SharedVariableResourceModel, patch railway.EnvironmentConfig, message string) error {
	if err := r.checkEnvironmentProject(ctx, data); err != nil {
		return err
	}
	if err := commitAndWaitForEnvironmentPatch(ctx, *r.client, data.EnvironmentId.ValueString(), patch, message); err != nil {
		// Railway patch errors can contain the submitted value.
		return fmt.Errorf("check the environment's staged changes and patch status in Railway")
	}
	return nil
}
