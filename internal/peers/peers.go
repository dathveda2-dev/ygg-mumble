package peers

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// PublicNodesURL is the community-maintained Yggdrasil public peers JSON endpoint.
const PublicNodesURL = "https://publicpeers.neilalexander.dev/publicnodes.json"

// FallbackPeers is used if fetching PublicNodesURL fails or times out.
var FallbackPeers = []string{
	"quic://ygg-de.f0x.es:443",
	"tls://ygg-de.f0x.es:443",
	"quic://ygg.mkg20001.io:443",
	"tls://ygg.mkg20001.io:443",
	"quic://lon.ygg.yt:443",
	"tls://lon.ygg.yt:443",
	"quic://nyc.ygg.yt:443",
	"tls://nyc.ygg.yt:443",
}

// ProbeResult represents a tested peer URI and its measured latency.
type ProbeResult struct {
	URI       string `json:"uri"`
	LatencyMs int64  `json:"latencyMs"`
}

// ParsePublicNodesJSON parses the publicnodes.json structure into a deduplicated list of QUIC/TLS/TCP URIs.
func ParsePublicNodesJSON(data []byte) ([]string, error) {
	var regions map[string]map[string]struct {
		Up bool `json:"up"`
	}
	if err := json.Unmarshal(data, &regions); err != nil {
		return nil, err
	}

	seen := make(map[string]struct{})
	var uris []string
	for _, nodes := range regions {
		for uri, info := range nodes {
			if !info.Up {
				continue
			}
			if !isSupportedScheme(uri) {
				continue
			}
			if _, ok := seen[uri]; !ok {
				seen[uri] = struct{}{}
				uris = append(uris, uri)
			}
		}
	}
	sort.Slice(uris, func(i, j int) bool {
		return schemePriority(uris[i]) < schemePriority(uris[j])
	})
	return uris, nil
}

func isSupportedScheme(uri string) bool {
	return strings.HasPrefix(uri, "quic://") ||
		strings.HasPrefix(uri, "tls://") ||
		strings.HasPrefix(uri, "tcp://")
}

func schemePriority(uri string) int {
	switch {
	case strings.HasPrefix(uri, "quic://"):
		return 0
	case strings.HasPrefix(uri, "tls://"):
		return 1
	case strings.HasPrefix(uri, "tcp://"):
		return 2
	default:
		return 3
	}
}

// FetchPublicPeers fetches live public peers from PublicNodesURL, falling back to FallbackPeers on error.
func FetchPublicPeers(ctx context.Context) []string {
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, PublicNodesURL, nil)
	if err != nil {
		return append([]string(nil), FallbackPeers...)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return append([]string(nil), FallbackPeers...)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return append([]string(nil), FallbackPeers...)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return append([]string(nil), FallbackPeers...)
	}

	uris, err := ParsePublicNodesJSON(body)
	if err != nil || len(uris) == 0 {
		return append([]string(nil), FallbackPeers...)
	}
	return uris
}

// ProbePeers concurrently tests reachability of candidate peer URIs and returns up to maxResults sorted by latency.
func ProbePeers(ctx context.Context, uris []string, maxResults int) []ProbeResult {
	if maxResults <= 0 {
		maxResults = 3
	}
	if len(uris) > 40 {
		uris = uris[:40]
	}

	var (
		mu      sync.Mutex
		results []ProbeResult
		wg      sync.WaitGroup
	)

	sem := make(chan struct{}, 12)
	for _, rawURI := range uris {
		wg.Add(1)
		go func(u string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			ms, ok := probeOne(ctx, u, 2*time.Second)
			if !ok {
				return
			}
			mu.Lock()
			results = append(results, ProbeResult{URI: u, LatencyMs: ms})
			mu.Unlock()
		}(rawURI)
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		if results[i].LatencyMs == results[j].LatencyMs {
			return schemePriority(results[i].URI) < schemePriority(results[j].URI)
		}
		return results[i].LatencyMs < results[j].LatencyMs
	})

	if len(results) > maxResults {
		results = results[:maxResults]
	}
	return results
}

func probeOne(ctx context.Context, rawURI string, timeout time.Duration) (int64, bool) {
	parsed, err := url.Parse(rawURI)
	if err != nil || parsed.Host == "" {
		return 0, false
	}

	network := "tcp"
	if parsed.Scheme == "quic" {
		network = "udp"
	}

	dialer := net.Dialer{Timeout: timeout}
	start := time.Now()
	conn, err := dialer.DialContext(ctx, network, parsed.Host)
	if err != nil {
		return 0, false
	}
	conn.Close()
	ms := time.Since(start).Milliseconds()
	if ms < 1 {
		ms = 1
	}
	return ms, true
}
