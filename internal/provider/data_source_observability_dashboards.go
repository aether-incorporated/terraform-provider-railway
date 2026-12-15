package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/Khan/genqlient/graphql"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type observabilityDashboardsDataSource struct{ client graphql.Client }

type dashboardState struct {
	Revision string               `tfsdk:"revision"`
	ID       string               `tfsdk:"id"`
	Items    []dashboardItemState `tfsdk:"items"`
}
type dashboardItemState struct {
	MonitorIDs      []string `tfsdk:"monitor_ids"`
	ID              string   `tfsdk:"id"`
	DashboardItemID string   `tfsdk:"dashboard_item_id"`
	Name            string   `tfsdk:"name"`
	Description     *string  `tfsdk:"description"`
	Type            string   `tfsdk:"type"`
	Config          string   `tfsdk:"config_json"`
	DisplayConfig   string   `tfsdk:"display_config_json"`
}

func newObservabilityDashboardsDataSource() datasource.DataSource {
	return &observabilityDashboardsDataSource{}
}
func (*observabilityDashboardsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_observability_dashboards"
}
func (*observabilityDashboardsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Read the observability dashboards and widget layouts returned by Railway's environment dashboard API, including RailQL panel queries and visualizations.",
		Attributes: map[string]schema.Attribute{
			"id":             schema.StringAttribute{Computed: true, MarkdownDescription: "Environment ID."},
			"environment_id": schema.StringAttribute{Required: true, MarkdownDescription: "Environment to query."},
			"dashboards": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Dashboards sorted by Railway ID.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":       schema.StringAttribute{Computed: true, MarkdownDescription: "Railway dashboard ID."},
						"revision": schema.StringAttribute{Computed: true, MarkdownDescription: "Dashboard revision reported by Railway."},
						"items": schema.ListNestedAttribute{
							Computed:            true,
							MarkdownDescription: "Widgets sorted by instance ID. Display configuration determines their positions.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id":                  schema.StringAttribute{Computed: true, MarkdownDescription: "Dashboard item instance ID."},
									"monitor_ids":         schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "IDs of monitors attached to this widget."},
									"dashboard_item_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Underlying widget ID."},
									"name":                schema.StringAttribute{Computed: true},
									"description":         schema.StringAttribute{Computed: true},
									"type":                schema.StringAttribute{Computed: true},
									"config_json":         schema.StringAttribute{Computed: true, MarkdownDescription: "Widget configuration as JSON, including query and visualization for RailQL panels."},
									"display_config_json": schema.StringAttribute{Computed: true, MarkdownDescription: "Railway display configuration as normalized JSON."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *observabilityDashboardsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*graphql.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected client type", fmt.Sprintf("Expected *graphql.Client, got %T", req.ProviderData))
		return
	}
	d.client = *client
}

func (d *observabilityDashboardsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var env string
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("environment_id"), &env)...)
	if resp.Diagnostics.HasError() {
		return
	}
	boards, err := readObservabilityDashboards(ctx, d.client, env)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read observability dashboards", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_id"), env)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), env)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("dashboards"), boards)...)
}

func readObservabilityDashboards(ctx context.Context, client graphql.Client, env string) ([]dashboardState, error) {
	boards := make([]dashboardState, 0)
	var after *string
	for {
		response, err := getObservabilityDashboards(ctx, client, env, after)
		if err != nil {
			return nil, err
		}
		page := response.ObservabilityDashboards
		for _, edge := range page.Edges {
			board := dashboardState{ID: edge.Node.Id, Revision: edge.Node.Revision, Items: make([]dashboardItemState, 0, len(edge.Node.Items))}
			for _, instance := range edge.Node.Items {
				var layout any
				decoder := json.NewDecoder(bytes.NewReader(instance.DisplayConfig))
				decoder.UseNumber()
				if err := decoder.Decode(&layout); err != nil {
					return nil, fmt.Errorf("read display configuration of widget %s: %w", instance.Id, err)
				}
				display, err := json.Marshal(layout)
				if err != nil {
					return nil, err
				}
				widget := instance.DashboardItem
				config, err := json.Marshal(widget.Config)
				if err != nil {
					return nil, err
				}
				monitorIDs := make([]string, 0, len(widget.Monitors))
				for _, monitor := range widget.Monitors {
					monitorIDs = append(monitorIDs, monitor.Id)
				}
				sort.Strings(monitorIDs)
				board.Items = append(board.Items, dashboardItemState{
					MonitorIDs: monitorIDs, ID: instance.Id, DashboardItemID: widget.Id,
					Name: widget.Name, Description: widget.Description, Type: string(widget.Type),
					Config: string(config), DisplayConfig: string(display),
				})
			}
			sort.Slice(board.Items, func(i, j int) bool { return board.Items[i].ID < board.Items[j].ID })
			boards = append(boards, board)
		}
		if !page.PageInfo.HasNextPage {
			break
		}
		cursor := page.PageInfo.EndCursor
		if cursor == "" || (after != nil && cursor == *after) {
			return nil, fmt.Errorf("Railway returned a non-advancing dashboard cursor")
		}
		after = &cursor
	}
	sort.Slice(boards, func(i, j int) bool { return boards[i].ID < boards[j].ID })
	return boards, nil
}
