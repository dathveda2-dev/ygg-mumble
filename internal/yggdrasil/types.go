package yggdrasil

// SelfInfo holds the local node's identity and version.
type SelfInfo struct {
	Address      string `json:"address"`
	Subnet       string `json:"subnet"`
	PublicKey    string `json:"key"`
	BuildName    string `json:"build_name"`
	BuildVersion string `json:"build_version"`
}

// PeerInfo holds status for a single Yggdrasil peer.
type PeerInfo struct {
	URI       string `json:"uri"`
	Up        bool   `json:"up"`
	Inbound   bool   `json:"inbound"`
	LatencyMs int64  `json:"latencyMs"`
	RXBytes   uint64 `json:"bytes_recvd"`
	TXBytes   uint64 `json:"bytes_sent"`
	LastError string `json:"last_error,omitempty"`
}
