package inventory

import (
	"net/netip"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// Routes reads the kernel's routing tables alone, without the rest of the
// inventory. It reads files of /proc only, so it works inside the unit's
// sandbox, which allows no netlink socket (#706).
func (c *Collector) Routes() []*agentv1.InventoryRoute {
	return c.routes(&section{})
}

// ConnectedSubnet returns the IPv4 network a route reaches directly, without a
// gateway. It is what "on the same network" means for Wake-on-LAN (#706): a
// default route, a route through a gateway, a link-local network and a network
// too small to have a broadcast address are not one.
func ConnectedSubnet(r *agentv1.InventoryRoute) (netip.Prefix, bool) {
	if r.GetFamily() != "inet" || r.GetGateway() != "" {
		return netip.Prefix{}, false
	}
	p, err := netip.ParsePrefix(r.GetDestination())
	if err != nil || !p.Addr().Is4() || p.Addr().IsLoopback() || p.Addr().IsLinkLocalUnicast() || p.Bits() < 8 || p.Bits() > 30 {
		return netip.Prefix{}, false
	}
	return p.Masked(), true
}
