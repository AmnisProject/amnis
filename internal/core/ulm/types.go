// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"context"
	"io"
)

// RouteID defines the routing policy for a matched domain or CIDR.
// 0 = Bypass (direct WAN), 1 = Default VPN route, >1 = Specific VPN route.
type RouteID uint32

const (
	// RouteBypass indicates the destination must bypass the VPN tunnel.
	RouteBypass RouteID = 0
	// RouteDefault indicates the destination must use the default VPN tunnel.
	RouteDefault RouteID = 1
)

// ProviderStatus defines the operational state of a list provider.
type ProviderStatus uint8

const (
	// StatusIdle represents a provider with no active operation.
	StatusIdle ProviderStatus = iota
	// StatusFetching indicates the provider is currently downloading or normalizing.
	StatusFetching
	// StatusSuccess indicates the last update succeeded.
	StatusSuccess
	// StatusError indicates the last update failed.
	StatusError
	// StatusSuspicious indicates the sanity check flagged a drastic list shrinkage.
	StatusSuspicious
)

// Provider represents an external or local source of domain/CIDR unlock lists.
// All 64-bit fields are placed first for 8-byte alignment on 32-bit MIPS.
type Provider struct {
	LastSuccess int64
	LastAttempt int64
	Entries     uint64

	ID      string         `json:"id"`
	Name    string         `json:"name"`
	URL     string         `json:"url"`
	Status  ProviderStatus `json:"status"`
	Tags    []string       `json:"tags"`
	RouteID RouteID        `json:"route_id"`
}

// Engine defines the domain matching index contract.
type Engine interface {
	Add(domain string, id RouteID)
	Match(domain string) (RouteID, bool)
	Clear()
}

// EngineL3 defines the IPv4 CIDR storage contract for direct IPSet population.
type EngineL3 interface {
	Add(cidr string, id RouteID) error
	CIDRs() []string
	Count() int
	Clear()
}

// SourceFetcher acquires raw list streams for a provider.
type SourceFetcher interface {
	Fetch(ctx context.Context, p *Provider) (io.ReadCloser, error)
}

// Normalizer parses raw list streams into normalized domains and CIDRs.
type Normalizer interface {
	Normalize(ctx context.Context, r io.Reader, callback func(string, ContentType)) error
}

// IPSetBatchAdder is a consumer-side interface for injecting L3 CIDR entries into a kernel IPSet.
type IPSetBatchAdder interface {
	AddBatch(ctx context.Context, name string, entries []string) error
}

// ContentType classifies an entry parsed from a list stream.
type ContentType uint8

const (
	// TypeUnknown represents an unrecognized line.
	TypeUnknown ContentType = iota
	// TypeDomain represents a normalized domain name.
	TypeDomain
	// TypeCIDR represents an IPv4 address or CIDR range.
	TypeCIDR
	// TypeAdBlock represents an AdBlock-syntax domain rule (||example.com^).
	TypeAdBlock
	// TypeComment represents a comment or blank line.
	TypeComment
)
