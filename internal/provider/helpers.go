package provider

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/lifeofguenter/terraform-provider-uptime-kuma/internal/kuma"
)

// base is what every resource and data source shares: the client the
// provider configured.
type base struct {
	client *kuma.Client
}

func (b *base) configure(providerData any, diags *diag.Diagnostics) {
	if providerData == nil {
		return
	}

	client, ok := providerData.(*kuma.Client)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("Expected *kuma.Client, got %T.", providerData))

		return
	}

	b.client = client
}

// importID reads a numeric id given to terraform import into the id
// attribute.
func importID(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil || id <= 0 {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected a numeric id, got %q.", req.ID))

		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// nullIfEmpty maps the empty string the server stores for "not set" to null.
func nullIfEmpty(s string) types.String {
	if s == "" {
		return types.StringNull()
	}

	return types.StringValue(s)
}

func stringPtrValue(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}

	return nullIfEmpty(*s)
}

func stringPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}

	s := v.ValueString()

	return &s
}

func int64Values(ctx context.Context, set types.Set, diags *diag.Diagnostics) []int64 {
	if set.IsNull() || set.IsUnknown() {
		return []int64{}
	}

	var ids []int64

	diags.Append(set.ElementsAs(ctx, &ids, false)...)
	slices.Sort(ids)

	return ids
}

func int64Set(ids []int64) types.Set {
	elems := make([]attr.Value, 0, len(ids))
	for _, id := range ids {
		elems = append(elems, types.Int64Value(id))
	}

	return types.SetValueMust(types.Int64Type, elems)
}

func stringValues(ctx context.Context, v interface {
	ElementsAs(context.Context, any, bool) diag.Diagnostics
	IsNull() bool
	IsUnknown() bool
}, diags *diag.Diagnostics,
) []string {
	out := []string{}
	if v.IsNull() || v.IsUnknown() {
		return out
	}

	diags.Append(v.ElementsAs(ctx, &out, false)...)

	return out
}

func stringSet(values []string) types.Set {
	elems := make([]attr.Value, 0, len(values))
	for _, s := range values {
		elems = append(elems, types.StringValue(s))
	}

	return types.SetValueMust(types.StringType, elems)
}

func stringList(values []string) types.List {
	elems := make([]attr.Value, 0, len(values))
	for _, s := range values {
		elems = append(elems, types.StringValue(s))
	}

	return types.ListValueMust(types.StringType, elems)
}

func errorDiag(diags *diag.Diagnostics, action string, err error) {
	diags.AddError(action, err.Error())
}
