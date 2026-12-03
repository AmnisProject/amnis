package parsers

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

// ParseAmneziaVPN parses vpn:// links (Base64 + Zlib + JSON) and strictly validates AWG 3.1+ Mode A.
func ParseAmneziaVPN(input string, log *slog.Logger) (*TransportConfig, error) {
	l := safeLogger(log).With(slog.String("component", "parser-amnezia"))
	l.Debug("starting Amnezia VPN link parsing")

	if !strings.HasPrefix(input, "vpn://") {
		return nil, errors.New("not an amnezia vpn link")
	}

	b64Data := input[6:]
	if i := len(b64Data) % 4; i != 0 {
		b64Data += strings.Repeat("=", 4-i)
	}

	compressed, err := base64.URLEncoding.DecodeString(b64Data)
	if err != nil {
		compressed, err = base64.StdEncoding.DecodeString(b64Data)
		if err != nil {
			l.Warn("base64 decode failed", slog.Any("error", err))
			return nil, fmt.Errorf("base64 decode failed: %w", err)
		}
	}

	rawJSON, err := DecompressZlib(compressed)
	if err != nil {
		l.Warn("zlib decompress failed", slog.Any("error", err))
		return nil, fmt.Errorf("zlib decompress failed: %w", err)
	}

	var data map[string]any
	if err := json.Unmarshal(rawJSON, &data); err != nil {
		l.Warn("json unmarshal failed", slog.Any("error", err))
		return nil, fmt.Errorf("json unmarshal failed: %w", err)
	}

	l.Debug("decompressed Amnezia JSON", slog.Int("bytes", len(rawJSON)))
	return mapAmneziaJSONToConfig(data, l)
}

func mapAmneziaJSONToConfig(data map[string]any, l *slog.Logger) (*TransportConfig, error) {
	cfg := NewTransportConfig()
	cfg.Name, _ = data["description"].(string)

	containers, ok := data["containers"].([]any)
	if !ok || len(containers) == 0 {
		return nil, errors.New("no containers found in config")
	}

	container, ok := containers[0].(map[string]any)
	if !ok || container == nil {
		return nil, errors.New("invalid container object in config")
	}

	containerName, _ := container["container"].(string)
	host, _ := data["hostName"].(string)
	host = strings.TrimSpace(host)

	var portVal any
	switch containerName {
	case "amnezia-awg", "amnezia-awg2", "amnezia-awg3":
		cfg.Protocol = ProtoAWG
		if awg, ok := container["awg"].(map[string]any); ok {
			portVal = awg["port"]
			if err := mapAWGContainer(cfg, awg); err != nil {
				return nil, err
			}
		}
	default:
		return nil, fmt.Errorf("unsupported amnezia container: %s", containerName)
	}

	if host != "" && portVal != nil {
		portStr, err := formatPort(portVal)
		if err != nil {
			return nil, err
		}
		cfg.Endpoint = fmt.Sprintf("%s:%s", host, portStr)
	}

	resolveAmneziaDNSPlaceholders(cfg, data)

	if err := validateAWGConfig(cfg); err != nil {
		l.Warn("Amnezia VPN link rejected", slog.Any("error", err))
		return nil, err
	}

	l.Info("mapped Amnezia VPN configuration",
		slog.String("name", cfg.Name),
		slog.String("endpoint", cfg.Endpoint))

	return cfg, nil
}

func formatPort(v any) (string, error) {
	switch p := v.(type) {
	case float64:
		if p != float64(int(p)) || p < 1 || p > 65535 {
			return "", fmt.Errorf("invalid port %v", p)
		}
		return strconv.Itoa(int(p)), nil
	case string:
		p = strings.TrimSpace(p)
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("invalid port %q", p)
		}
		return strconv.Itoa(n), nil
	default:
		return "", fmt.Errorf("unsupported port type %T", v)
	}
}

func mapAWGContainer(cfg *TransportConfig, awg map[string]any) error {
	for k, v := range awg {
		if k == "last_config" || k == "port" || k == "transport_proto" || v == nil {
			continue
		}
		if err := handleAWGInterface(cfg, strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(fmt.Sprintf("%v", v))); err != nil {
			return err
		}
	}

	lastConf, ok := awg["last_config"].(string)
	if !ok || strings.TrimSpace(lastConf) == "" {
		return extractCascadeRelay(cfg, awg)
	}

	var lc map[string]any
	if err := json.Unmarshal([]byte(lastConf), &lc); err != nil {
		return extractCascadeRelay(cfg, awg)
	}

	if err := extractCascadeRelay(cfg, awg, lc); err != nil {
		return err
	}

	if pk, ok := lc["client_priv_key"].(string); ok && pk != "" {
		cfg.Auth["PrivateKey"] = pk
	}
	if pub, ok := lc["server_pub_key"].(string); ok && pub != "" {
		cfg.Auth["PublicKey"] = pub
	}
	if psk, ok := lc["psk_key"].(string); ok && psk != "" {
		cfg.Auth["PresharedKey"] = psk
	}
	applyJSONMTU(cfg, lc["mtu"])

	for k, v := range lc {
		if k == "config" || k == "mtu" || v == nil {
			continue
		}
		if err := handleAWGInterface(cfg, strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(fmt.Sprintf("%v", v))); err != nil {
			return err
		}
	}

	if rawCfg, ok := lc["config"].(string); ok && strings.Contains(rawCfg, "[Interface]") {
		if parsed, err := parseAWGINIRaw(rawCfg); err == nil {
			mergeEmbeddedINI(cfg, parsed)
		}
	}
	return nil
}

func applyJSONMTU(cfg *TransportConfig, raw any) {
	switch m := raw.(type) {
	case string:
		if v, err := strconv.Atoi(strings.TrimSpace(m)); err == nil {
			cfg.MTU = v
		}
	case float64:
		cfg.MTU = int(m)
	}
}

func mergeEmbeddedINI(dst, src *TransportConfig) {
	for k, v := range src.Obfs {
		dst.Obfs[k] = v
	}
	for k, v := range src.Auth {
		if dst.Auth[k] == "" && v != "" {
			dst.Auth[k] = v
		}
	}
	if len(dst.Address) == 0 {
		dst.Address = src.Address
	}
	if len(dst.DNS) == 0 {
		dst.DNS = src.DNS
	}
	if len(dst.AllowedIPs) == 0 {
		dst.AllowedIPs = src.AllowedIPs
	}
	if dst.MTU == 0 {
		dst.MTU = src.MTU
	}
	if dst.PersistentKeepalive == 0 {
		dst.PersistentKeepalive = src.PersistentKeepalive
	}
	if dst.Endpoint == "" {
		dst.Endpoint = src.Endpoint
	}
}

// resolveAmneziaDNSPlaceholders substitutes official AmneziaVPN template variables
// ($PRIMARY_DNS, $SECONDARY_DNS) using top-level dns1/dns2 fields from the vpn:// JSON payload.
func resolveAmneziaDNSPlaceholders(cfg *TransportConfig, data map[string]any) {
	dns1, _ := data["dns1"].(string)
	dns2, _ := data["dns2"].(string)
	dns1 = strings.TrimSpace(dns1)
	dns2 = strings.TrimSpace(dns2)

	resolved := make([]string, 0, len(cfg.DNS))
	for _, entry := range cfg.DNS {
		switch strings.TrimSpace(entry) {
		case "$PRIMARY_DNS":
			if dns1 != "" {
				resolved = append(resolved, dns1)
			}
		case "$SECONDARY_DNS":
			if dns2 != "" {
				resolved = append(resolved, dns2)
			}
		default:
			if !strings.HasPrefix(strings.TrimSpace(entry), "$") {
				resolved = append(resolved, entry)
			}
		}
	}
	cfg.DNS = resolved
}
