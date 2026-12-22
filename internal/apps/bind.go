package apps

import (
	"bytes"
	"errors"
	"net"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultBindAddress is the safe default host bind address for published app
// ports (#988, ECO-3, SEC-1).
const DefaultBindAddress = "127.0.0.1"

// ValidateBindAddress checks that addr is a valid IPv4 or IPv6 literal.
func ValidateBindAddress(addr string) (string, error) {
	a := strings.TrimSpace(addr)
	if a == "" {
		return "", errors.New("bind address must not be empty")
	}
	ip := net.ParseIP(a)
	if ip == nil {
		return "", errors.New("bind address must be a valid IPv4 or IPv6 address (for example 127.0.0.1 or 0.0.0.0)")
	}
	return ip.String(), nil
}

// ApplyDefaultBindAddress sets bindAddr on any published port in composeYAML
// that does not already specify a host bind address (#988). Ports that already
// specify a bind address (or host_ip) are left untouched.
func ApplyDefaultBindAddress(composeYAML, bindAddr string) (string, error) {
	norm, err := ValidateBindAddress(bindAddr)
	if err != nil {
		return composeYAML, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(composeYAML), &doc); err != nil {
		return composeYAML, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return composeYAML, nil
	}
	_, services := mapGet(doc.Content[0], "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return composeYAML, nil
	}
	changed := false
	for i := 1; i < len(services.Content); i += 2 {
		svc := services.Content[i]
		if svc.Kind != yaml.MappingNode {
			continue
		}
		_, ports := mapGet(svc, "ports")
		if ports == nil || ports.Kind != yaml.SequenceNode {
			continue
		}
		for idx, item := range ports.Content {
			switch item.Kind {
			case yaml.ScalarNode:
				bind, host, container, proto, ok := splitPort(item.Value)
				if !ok || bind != "" || host == "" || container == "" {
					continue
				}
				formattedBind := norm
				if strings.Contains(norm, ":") {
					formattedBind = "[" + norm + "]"
				}
				val := formattedBind + ":" + host + ":" + container
				if proto != "" {
					val += "/" + proto
				}
				ports.Content[idx] = scalarNode(val)
				changed = true
			case yaml.MappingNode:
				_, hostIP := mapGet(item, "host_ip")
				if hostIP != nil && strings.TrimSpace(hostIP.Value) != "" {
					continue
				}
				if hostIP != nil {
					hostIP.Value = norm
				} else {
					item.Content = append(item.Content, scalarNode("host_ip"), scalarNode(norm))
				}
				changed = true
			}
		}
	}
	if !changed {
		return composeYAML, nil
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return composeYAML, err
	}
	_ = enc.Close()
	return buf.String(), nil
}
