// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import "github.com/AmnisProject/amnis/internal/platform/rci/flex"

// ShowVersionResponse represents the primary identity of the router.
type ShowVersionResponse struct {
	Release      string          `json:"release"`
	Sandbox      string          `json:"sandbox"`
	Title        string          `json:"title"`
	Arch         string          `json:"arch"`
	NDM          flex.String     `json:"ndm"`
	NDW          VersionFeatures `json:"ndw"`
	Manufacturer string          `json:"manufacturer"`
	Vendor       string          `json:"vendor"`
	Model        string          `json:"model"`
	HWID         string          `json:"hw_id"`
	Device       string          `json:"device"`
	Region       string          `json:"region"`
}

// VersionFeatures contains comma-separated features and components.
type VersionFeatures struct {
	Features   string `json:"features"`
	Components string `json:"components"`
}

// InterfaceStatus represents the detailed status of a Keenetic interface.
type InterfaceStatus struct {
	ID            string               `json:"id"`
	Index         int                  `json:"index,omitempty"`
	Description   string               `json:"description"`
	Type          string               `json:"type"`
	Traits        []string             `json:"traits"`
	Link          flex.Bool            `json:"link"`
	Connected     flex.Bool            `json:"connected"`
	State         flex.Bool            `json:"state"`
	Address       string               `json:"address"`
	Mask          string               `json:"mask"`
	Uptime        int                  `json:"uptime,omitempty"`
	Global        flex.Bool            `json:"global,omitempty"`
	DefaultGW     flex.Bool            `json:"defaultgw,omitempty"`
	Priority      int                  `json:"priority,omitempty"`
	SecurityLevel string               `json:"security-level,omitempty"`
	MTU           int                  `json:"mtu,omitempty"`
	Role          []flex.String        `json:"role,omitempty"`
	UsedBy        []string             `json:"usedby,omitempty"`
	IPv6          *InterfaceIPv6Status `json:"ipv6,omitempty"`
	IP            *InterfaceIPStatus   `json:"ip,omitempty"`
	Wireguard     *WGStatus            `json:"wireguard,omitempty"`
}

// InterfaceIPv6Status represents IPv6 status on an interface.
type InterfaceIPv6Status struct {
	DefaultGW flex.Bool           `json:"defaultgw,omitempty"`
	Addresses []InterfaceIPv6Addr `json:"addresses,omitempty"`
}

// InterfaceIPv6Addr represents a detailed IPv6 address record.
type InterfaceIPv6Addr struct {
	Address      string `json:"address"`
	PrefixLength int    `json:"prefix-length"`
	Proto        string `json:"proto"`
	ValidLife    string `json:"valid-lifetime"`
}

// InterfaceIPStatus represents IPv4 status including DNS.
type InterfaceIPStatus struct {
	Address    []InterfaceAddrEntry `json:"address,omitempty"`
	NameServer []InterfaceAddrEntry `json:"name-server,omitempty"`
}

// WGStatus represents the live state of a Wireguard/AmneziaWG interface and its peers.
type WGStatus struct {
	PublicKey  string         `json:"public-key"`
	ListenPort int            `json:"listen-port"`
	Status     string         `json:"status"`
	Peer       []WGPeerStatus `json:"peer,omitempty"`
	ASC        *WGObfuscation `json:"asc,omitempty"`
}

// WGPeerStatus represents the live telemetry of a peer.
type WGPeerStatus struct {
	PublicKey     string    `json:"public-key"`
	RemoteAddress string    `json:"remote-endpoint-address"`
	RemotePort    int       `json:"remote-port"`
	LocalAddress  string    `json:"local-endpoint-address"`
	LocalPort     int       `json:"local-port"`
	Via           string    `json:"via"`
	RXBytes       int64     `json:"rxbytes"`
	TXBytes       int64     `json:"txbytes"`
	LastHandshake int       `json:"last-handshake"`
	Online        flex.Bool `json:"online"`
	Enabled       flex.Bool `json:"enabled"`
	FwMark        int64     `json:"fwmark"`
}

// InterfaceConfig represents the RCI payload for creating or updating an interface.
type InterfaceConfig struct {
	Name          string                  `json:"name,omitempty"`
	Description   string                  `json:"description,omitempty"`
	SecurityLevel *InterfaceSecurityLevel `json:"security-level,omitempty"`
	Up            bool                    `json:"up,omitempty"`
	Down          bool                    `json:"down,omitempty"`
	IP            *InterfaceIPConf        `json:"ip,omitempty"`
	Wireguard     *WGConfig               `json:"wireguard,omitempty"`
	Schedule      *flex.No                `json:"schedule,omitempty"`
}

// InterfaceSecurityLevel configures the Keenetic firewall security zone of an interface.
type InterfaceSecurityLevel struct {
	Public bool `json:"public,omitempty"`
}

// RunningInterfaceConfig decodes the persisted NDM configuration from GET /rci/show/rc/interface/<name>.
type RunningInterfaceConfig struct {
	Description string    `json:"description,omitempty"`
	Up          bool      `json:"up,omitempty"`
	Wireguard   *WGConfig `json:"wireguard,omitempty"`
}

// InterfaceIPConf handles IP-specific settings.
type InterfaceIPConf struct {
	Global  *InterfaceGlobalConf `json:"global,omitempty"`
	MTU     string               `json:"mtu,omitempty"`
	TCP     *InterfaceTCPConf    `json:"tcp,omitempty"`
	Address []InterfaceAddrEntry `json:"address,omitempty"`
}

// InterfaceGlobalConf represents global IP settings.
type InterfaceGlobalConf struct {
	Auto bool `json:"auto"`
}

// InterfaceTCPConf handles TCP-level optimizations.
type InterfaceTCPConf struct {
	AdjustMSS *InterfaceMSSConf `json:"adjust-mss,omitempty"`
}

// InterfaceMSSConf represents Maximum Segment Size clamping options.
type InterfaceMSSConf struct {
	PMTU bool `json:"pmtu"`
}

// InterfaceAddrEntry represents a single IP address assignment entry.
type InterfaceAddrEntry struct {
	No      bool   `json:"no,omitempty"`
	Address string `json:"address,omitempty"`
	Mask    string `json:"mask,omitempty"`
}

// WGConfig represents Wireguard/AmneziaWG configuration payload.
type WGConfig struct {
	PrivateKey string         `json:"private-key,omitempty"`
	ListenPort *flex.No       `json:"listen-port,omitempty"`
	Peer       []WGPeerConfig `json:"peer,omitempty"`
	ASC        *WGObfuscation `json:"asc,omitempty"`
}

// WGObfuscation represents AmneziaWG 3.1+ Mode A (asc) parameters (31 RCI fields on KeeneticOS 5.2+).
// KeeneticOS 5.2 RCI expects integer values for jc/jmin/jmax/s1..s4, timer ranges, random-trailers (0|1),
// and disable-cookies (0|1), while h1..h4, i1..i5, and header-protection-key are strings.
type WGObfuscation struct {
	Jc   *int `json:"jc,omitempty"`
	Jmin *int `json:"jmin,omitempty"`
	Jmax *int `json:"jmax,omitempty"`

	S1 *int `json:"s1,omitempty"`
	S2 *int `json:"s2,omitempty"`
	S3 *int `json:"s3,omitempty"`
	S4 *int `json:"s4,omitempty"`

	H1 flex.String `json:"h1,omitempty"`
	H2 flex.String `json:"h2,omitempty"`
	H3 flex.String `json:"h3,omitempty"`
	H4 flex.String `json:"h4,omitempty"`

	I1 flex.String `json:"i1,omitempty"`
	I2 flex.String `json:"i2,omitempty"`
	I3 flex.String `json:"i3,omitempty"`
	I4 flex.String `json:"i4,omitempty"`
	I5 flex.String `json:"i5,omitempty"`

	HeaderProtectionKey         string `json:"header-protection-key,omitempty"`
	RandomTrailers              *int   `json:"random-trailers,omitempty"`
	DisableCookies              *int   `json:"disable-cookies,omitempty"`
	ContentPaddingAdditionStart *int   `json:"content-padding-addition-start,omitempty"`
	ContentPaddingAdditionEnd   *int   `json:"content-padding-addition-end,omitempty"`
	RekeyAfterTimeStart         *int   `json:"rekey-after-time-start,omitempty"`
	RekeyAfterTimeEnd           *int   `json:"rekey-after-time-end,omitempty"`
	RekeyTimeoutStart           *int   `json:"rekey-timeout-start,omitempty"`
	RekeyTimeoutEnd             *int   `json:"rekey-timeout-end,omitempty"`
	RejectAfterTimeStart        *int   `json:"reject-after-time-start,omitempty"`
	RejectAfterTimeEnd          *int   `json:"reject-after-time-end,omitempty"`
	KeepaliveTimeoutStart       *int   `json:"keepalive-timeout-start,omitempty"`
	KeepaliveTimeoutEnd         *int   `json:"keepalive-timeout-end,omitempty"`
	MaxHandshakeAttemptsStart   *int   `json:"max-handshake-attempts-start,omitempty"`
	MaxHandshakeAttemptsEnd     *int   `json:"max-handshake-attempts-end,omitempty"`
}

// WGPeerConfig represents a single peer configuration.
type WGPeerConfig struct {
	Key               string          `json:"key"`
	AllowIPs          []WGAllowIPConf `json:"allow-ips,omitempty"`
	Comment           string          `json:"comment,omitempty"`
	KeepaliveInterval *WGKeepalive    `json:"keepalive-interval,omitempty"`
	PresharedKey      string          `json:"preshared-key,omitempty"`
	Endpoint          *WGEndpoint     `json:"endpoint,omitempty"`
}

// WGAllowIPConf represents an allowed IP range for a peer.
type WGAllowIPConf struct {
	No      bool   `json:"no,omitempty"`
	Address string `json:"address,omitempty"`
	Mask    string `json:"mask,omitempty"`
}

// WGKeepalive handles peer keepalive intervals.
type WGKeepalive struct {
	Interval int `json:"interval"`
}

// WGEndpoint represents a peer endpoint address.
type WGEndpoint struct {
	Address string `json:"address"`
}
