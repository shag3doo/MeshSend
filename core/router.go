package core

// SmartMultiSendThreshold is the minimum transfer size (25 MB) that activates
// HubRelay or StripeAndSwap when sending to 2+ peers.
const SmartMultiSendThreshold int64 = 25 * 1024 * 1024

// TransferMode selects how multi-peer transfers are routed.
type TransferMode string

const (
	ModeDirect        TransferMode = "direct"
	ModeHubRelay      TransferMode = "hub-relay"
	ModeStripeAndSwap TransferMode = "stripe-and-swap"
)

// SelectTransferMode implements MeshSend's automatic transfer mode selection:
//   - ModeDirect: 1-to-1, < 25 MB, or all recipients on LAN.
//   - ModeHubRelay: >= 25 MB, >= 2 peers, mixed LAN + remote (picks wired LAN peer first).
//   - ModeStripeAndSwap: >= 25 MB, >= 2 peers, all recipients remote.
//
// Returns the chosen mode and, for ModeHubRelay, the index of the selected LAN hub in targets (-1 otherwise).
func SelectTransferMode(totalBytes int64, targets []Peer) (TransferMode, int) {
	if len(targets) < 2 || totalBytes < SmartMultiSendThreshold {
		return ModeDirect, -1
	}

	lanIndices := make([]int, 0, len(targets))
	wiredHub := -1
	for i, p := range targets {
		ep, ok := p.BestEndpoint()
		if ok && ep.Kind == RouteLAN {
			lanIndices = append(lanIndices, i)
			if wiredHub == -1 && (p.Wired || ep.Wired) {
				wiredHub = i
			}
		}
	}

	if len(lanIndices) == len(targets) {
		return ModeDirect, -1
	}
	if len(lanIndices) > 0 {
		if wiredHub != -1 {
			return ModeHubRelay, wiredHub
		}
		return ModeHubRelay, lanIndices[0]
	}
	return ModeStripeAndSwap, -1
}
