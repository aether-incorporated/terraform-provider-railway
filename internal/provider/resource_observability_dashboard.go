package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/Khan/genqlient/graphql"
	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type observabilityDashboardResource struct{ client graphql.Client }

type managedDashboard struct {
	ID            types.String             `tfsdk:"id"`
	Revision      types.String             `tfsdk:"revision"`
	EnvironmentID string                   `tfsdk:"environment_id"`
	Items         map[string]managedWidget `tfsdk:"items"`
}

type managedWidget struct {
	WidgetID    string  `tfsdk:"dashboard_item_id"`
	Name        string  `tfsdk:"name"`
	Description *string `tfsdk:"description"`
	Type        string  `tfsdk:"type"`
	Config      string  `tfsdk:"config_json"`
	Display     string  `tfsdk:"display_config_json"`
}

var dashboardWidgetTypes = []string{
	"DNS_LOGS_ITEM", "HTTP_LOGS_ITEM", "HTTP_METRICS_ITEM", "NETWORK_LOGS_ITEM",
	"PROJECT_USAGE_ITEM", "RAILQL_ITEM", "SERVICE_LOGS_ITEM", "SERVICE_METRICS_ITEM", "VOLUME_METRICS_ITEM",
}

func newObservabilityDashboardResource() resource.Resource {
	return &observabilityDashboardResource{}
}

func (*observabilityDashboardResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_observability_dashboard"
}

func (*observabilityDashboardResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	uuid := stringvalidator.RegexMatches(uuidRegex(), "must be a Railway UUID")
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the complete widget layout of an environment dashboard. Removing a widget from configuration removes it on the next apply. Destroy releases ownership and leaves the dashboard in Railway. Import an existing dashboard before editing it. Updates use the dashboard revision to detect concurrent edits. Dashboards containing monitors or unknown widget types support read and import only.",
		Attributes: map[string]schema.Attribute{
			"id":       schema.StringAttribute{Computed: true, MarkdownDescription: "Railway dashboard ID."},
			"revision": schema.StringAttribute{Computed: true, MarkdownDescription: "Revision used to check for concurrent edits."},
			"environment_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Environment containing the dashboard.",
				Validators:          []validator.String{uuid},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"items": schema.MapNestedAttribute{
				Required:            true,
				MarkdownDescription: "Widgets keyed by stable item instance UUID. Layout coordinates determine placement. Keep both UUIDs stable across edits.",
				Validators:          []validator.Map{mapvalidator.SizeAtLeast(1), mapvalidator.KeysAre(uuid)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"dashboard_item_id":   schema.StringAttribute{Required: true, Validators: []validator.String{uuid}, MarkdownDescription: "Underlying widget UUID. Choose a distinct stable UUID for each new widget."},
						"name":                schema.StringAttribute{Required: true},
						"description":         schema.StringAttribute{Optional: true},
						"type":                schema.StringAttribute{Required: true, Validators: []validator.String{stringvalidator.OneOf(dashboardWidgetTypes...)}},
						"config_json":         schema.StringAttribute{Required: true, MarkdownDescription: "Widget configuration as a JSON object, including query and visualization for RailQL panels."},
						"display_config_json": schema.StringAttribute{Required: true, MarkdownDescription: "Widget layout as a JSON object."},
					},
				},
			},
		},
	}
}

var _ resource.ResourceWithConfigure = (*observabilityDashboardResource)(nil)
var _ resource.ResourceWithImportState = (*observabilityDashboardResource)(nil)

func (r *observabilityDashboardResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*graphql.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected client type", fmt.Sprintf("Expected *graphql.Client, got %T", req.ProviderData))
		return
	}
	r.client = *client
}

// Keep JSON numbers exact when comparing layout values. Railway includes nulls for unset widget config fields.
func dashboardObject(raw string, omitNulls bool) (map[string]any, error) {
	var obj map[string]any
	if !json.Valid([]byte(raw)) {
		return nil, fmt.Errorf("expected valid JSON")
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&obj); err != nil || obj == nil {
		return nil, fmt.Errorf("expected a JSON object")
	}
	if omitNulls {
		for k, v := range obj {
			if v == nil {
				delete(obj, k)
			}
		}
	}
	return obj, nil
}

func dashboardInputs(items map[string]managedWidget) ([]ObservabilityDashboardUpdateInput, error) {
	keys := make([]string, 0, len(items))
	for id := range items {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	out := make([]ObservabilityDashboardUpdateInput, 0, len(items))
	widgetIDs := map[string]bool{}
	for _, id := range keys {
		w := items[id]
		if widgetIDs[w.WidgetID] {
			return nil, fmt.Errorf("duplicate widget UUID %q", w.WidgetID)
		}
		widgetIDs[w.WidgetID] = true
		if _, err := dashboardObject(w.Display, false); err != nil {
			return nil, fmt.Errorf("widget %s layout: %w", id, err)
		}
		if _, err := dashboardObject(w.Config, true); err != nil {
			return nil, fmt.Errorf("widget %s config: %w", id, err)
		}
		out = append(out, ObservabilityDashboardUpdateInput{Id: id, DisplayConfig: json.RawMessage(w.Display), DashboardItem: ObservabilityDashboardItemCreateInput{Id: w.WidgetID, Name: w.Name, Description: w.Description, Type: ObservabilityDashboardItemType(w.Type), Config: json.RawMessage(w.Config)}})
	}
	return out, nil
}

var compareDashboardNumbers = cmp.Comparer(func(a, b json.Number) bool {
	if a == b {
		return true
	}
	left, okLeft := new(big.Rat).SetString(a.String())
	right, okRight := new(big.Rat).SetString(b.String())
	return okLeft && okRight && left.Cmp(right) == 0
})

func preserveDashboardJSON(planned, remote string, config bool) string {
	old, err := dashboardObject(planned, config)
	got, e := dashboardObject(remote, config)
	if err == nil && e == nil && cmp.Equal(old, got, compareDashboardNumbers) {
		return planned
	}
	if e == nil && config {
		canonical, err := json.Marshal(got)
		if err == nil {
			return string(canonical)
		}
	}
	return remote
}
func (m *managedDashboard) refresh(board dashboardState) {
	items := make(map[string]managedWidget, len(board.Items))
	for _, item := range board.Items {
		prior := m.Items[item.ID]
		items[item.ID] = managedWidget{WidgetID: item.DashboardItemID, Name: item.Name, Description: item.Description, Type: item.Type, Config: preserveDashboardJSON(prior.Config, item.Config, true), Display: preserveDashboardJSON(prior.Display, item.DisplayConfig, false)}
	}
	m.ID = types.StringValue(board.ID)
	m.Revision = types.StringValue(board.Revision)
	m.Items = items
}

func (r *observabilityDashboardResource) find(ctx context.Context, m managedDashboard) (*dashboardState, error) {
	boards, err := readObservabilityDashboards(ctx, r.client, m.EnvironmentID)
	if err != nil {
		return nil, err
	}
	if m.ID.ValueString() == "" && len(boards) > 1 {
		return nil, fmt.Errorf("multiple dashboards returned for the environment; import the desired dashboard")
	}
	for _, b := range boards {
		if m.ID.ValueString() == "" || m.ID.ValueString() == b.ID {
			return &b, nil
		}
	}
	return nil, nil
}

func (r *observabilityDashboardResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m managedDashboard
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	inputs, err := dashboardInputs(m.Items)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dashboard widgets", err.Error())
		return
	}
	board, err := r.find(ctx, m)
	if err != nil {
		resp.Diagnostics.AddError("Unable to check dashboard", err.Error())
		return
	}
	if board == nil {
		result, err := createObservabilityDashboard(ctx, r.client, ObservabilityDashboardCreateInput{EnvironmentId: m.EnvironmentID, Items: inputs})
		if err != nil {
			resp.Diagnostics.AddError("Unable to create dashboard", err.Error())
			return
		}
		if !result.ObservabilityDashboardCreate {
			resp.Diagnostics.AddError("Unable to create dashboard", "Railway declined the create operation.")
			return
		}
		board, err = r.find(ctx, m)
		if err != nil {
			resp.Diagnostics.AddError("Unable to read created dashboard", err.Error())
			return
		}
		if board == nil {
			resp.Diagnostics.AddError("Missing dashboard", "Railway did not return the created dashboard.")
			return
		}
	}
	desired := m.Items
	m.refresh(*board)
	if !reflect.DeepEqual(desired, m.Items) {
		resp.Diagnostics.AddError("Dashboard differs from configuration", "An existing dashboard can be adopted by importing its environment and dashboard IDs.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *observabilityDashboardResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m managedDashboard
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	board, err := r.find(ctx, m)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read dashboard", err.Error())
		return
	}
	if board == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	m.refresh(*board)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *observabilityDashboardResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior managedDashboard
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	inputs, err := dashboardInputs(plan.Items)
	if err != nil {
		resp.Diagnostics.AddError("Invalid dashboard widgets", err.Error())
		return
	}
	board, err := r.find(ctx, prior)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read dashboard", err.Error())
		return
	}
	if board == nil || board.Revision != prior.Revision.ValueString() {
		resp.Diagnostics.AddError("Dashboard changed since planning", "Refresh and review a new plan before applying.")
		return
	}
	for _, item := range board.Items {
		if len(item.MonitorIDs) > 0 || !slices.Contains(dashboardWidgetTypes, item.Type) {
			resp.Diagnostics.AddError("Unable to safely replace dashboard widgets", fmt.Sprintf("Widget %s has monitors or an unsupported type. Review it in Railway before editing the dashboard.", item.ID))
			return
		}
	}
	result, err := updateObservabilityDashboard(ctx, r.client, board.ID, inputs, board.Revision)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update dashboard", err.Error())
		return
	}
	if !result.ObservabilityDashboardUpdate {
		resp.Diagnostics.AddError("Unable to update dashboard", "Railway declined the update operation.")
		return
	}
	board, err = r.find(ctx, prior)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read updated dashboard", err.Error())
		return
	}
	if board == nil {
		resp.Diagnostics.AddError("Missing dashboard", "Railway did not return the updated dashboard.")
		return
	}
	plan.refresh(*board)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Railway offers reset-to-default. Destroy only releases Terraform ownership.
func (*observabilityDashboardResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

func (*observabilityDashboardResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	env, id, ok := strings.Cut(req.ID, ":")
	if !ok || !uuidRegex().MatchString(env) || !uuidRegex().MatchString(id) {
		resp.Diagnostics.AddError("Invalid dashboard import ID", "Use environment_id:dashboard_id.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_id"), env)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
