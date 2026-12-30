// Package ext holds the fork-owned features of astxdev/multica. Upstream code
// calls into it through a few small hooks, each marked with a "FORK:" comment
// and listed in FORK.md. Every feature is off unless its flag is enabled.
package ext

import (
	"context"

	"github.com/multica-ai/multica/server/pkg/featureflag"
)

// Feature flag keys. With the standard env provider they are toggled by
// FF_EXT_MODEL_GATEWAY, FF_EXT_RUNTIME_LIMITS, FF_EXT_GUARDRAILS and FF_EXT_VERSIONS.
const (
	FlagModelGateway  = "ext_model_gateway"
	FlagRuntimeLimits = "ext_runtime_limits"
	FlagGuardrails    = "ext_guardrails"
	FlagVersions      = "ext_versions"
	FlagFlows         = "ext_flows"
	// FlagClientApproval requires the client to approve a post before it is queued.
	FlagClientApproval = "ext_client_approval"
	// FlagClientAutoAdjust hands a client's change request to the agent that
	// made the art. Off by default: the text comes from a public link.
	FlagClientAutoAdjust = "ext_client_auto_adjust"
	// FlagClients enables the agency's client records and the agents' brand API.
	FlagClients = "ext_clients"
)

func enabled(ctx context.Context, flags *featureflag.Service, key string) bool {
	return flags != nil && flags.IsEnabled(ctx, key, false)
}
