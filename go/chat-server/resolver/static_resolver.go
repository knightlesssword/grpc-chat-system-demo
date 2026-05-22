// resolver/static_resolver.go — a custom name resolver with a hardcoded address list.
//
// ── What is a gRPC name resolver? ────────────────────────────────────────────
//
// A name resolver translates a target string (e.g. "my-service") into a list
// of concrete backend addresses. The resolved addresses are fed to the load
// balancer, which picks one for each RPC.
//
// Built-in resolvers:
//   passthrough:///localhost:50051  — use the address literally, no resolution
//   dns:///hostname:port            — resolve via DNS; each A record = one address
//
// gRPC target format:  scheme:///authority/endpoint
//   scheme    — which resolver to use ("dns", "static", your custom name)
//   authority — optional; used for some DNS implementations
//   endpoint  — the name to resolve
//
// ── Why write a custom resolver? ─────────────────────────────────────────────
//
// Custom resolvers let you plug in any service discovery system:
//   Consul:     poll Consul's health API, update addresses on change
//   Kubernetes: watch Endpoints objects via the k8s API
//   etcd:       watch a key prefix, each value is a backend address
//   xDS:        receive address updates from a control plane (Envoy/Istio)
//
// This file implements the simplest possible custom resolver: a static list
// of addresses that never changes. Useful for:
//   - Testing load balancing without a real service discovery system
//   - Pinning traffic to known instances in development
//
// ── How client-side load balancing works ─────────────────────────────────────
//
//   1. grpc.NewClient("static:///localhost:50051,localhost:50053", ...)
//   2. gRPC calls staticResolver.Build() → staticResolver.Resolve()
//   3. Resolver calls cc.UpdateState({Addresses: [addr1, addr2]})
//   4. Load balancer (round_robin from service config) opens a connection
//      to EACH address.
//   5. Each RPC is sent to the next address in round-robin order.
//
// The result: two requests → first goes to :50051, second goes to :50053.
// If one address becomes unavailable, the balancer marks it unhealthy and
// routes only to the remaining addresses (no resolver change needed).
package resolver

import (
	"fmt"
	"strings"

	"google.golang.org/grpc/resolver"
)

const Scheme = "static"

// NewBuilder returns a resolver.Builder for the "static" scheme.
// Register it with: resolver.Register(resolver.NewBuilder())
// Then use:         grpc.NewClient("static:///addr1,addr2", ...)
func NewBuilder() resolver.Builder {
	return &staticBuilder{}
}

type staticBuilder struct{}

func (b *staticBuilder) Scheme() string { return Scheme }

// Build is called once per grpc.NewClient() call. It parses the endpoint
// (comma-separated addresses) and immediately pushes them to the balancer.
func (b *staticBuilder) Build(target resolver.Target, cc resolver.ClientConn, _ resolver.BuildOptions) (resolver.Resolver, error) {
	addrs := parseAddresses(target.Endpoint())
	if len(addrs) == 0 {
		return nil, fmt.Errorf("static resolver: no addresses in %q", target.Endpoint())
	}

	r := &staticResolver{cc: cc, addrs: addrs}
	r.start()
	return r, nil
}

type staticResolver struct {
	cc    resolver.ClientConn
	addrs []resolver.Address
}

func (r *staticResolver) start() {
	// UpdateState notifies the load balancer of the current address list.
	// For a static resolver this is called once and never changes.
	// A dynamic resolver (e.g. Consul) would call UpdateState whenever
	// the backend list changes.
	r.cc.UpdateState(resolver.State{Addresses: r.addrs})
	fmt.Printf("[resolver] static resolver resolved %d address(es): %v\n",
		len(r.addrs), addressStrings(r.addrs))
}

// ResolveNow is called when gRPC wants a fresh resolution (e.g. after a
// connection failure). Static addresses never change so we do nothing.
func (r *staticResolver) ResolveNow(_ resolver.ResolveNowOptions) {}

func (r *staticResolver) Close() {}

// parseAddresses splits "host1:port1,host2:port2" into resolver.Address slice.
func parseAddresses(endpoint string) []resolver.Address {
	var addrs []resolver.Address
	for _, s := range strings.Split(endpoint, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			addrs = append(addrs, resolver.Address{Addr: s})
		}
	}
	return addrs
}

func addressStrings(addrs []resolver.Address) []string {
	s := make([]string, len(addrs))
	for i, a := range addrs {
		s[i] = a.Addr
	}
	return s
}
