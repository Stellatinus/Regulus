package hub

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/CodexCircle/Regulus/internal/auth"
	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/inventory"
)

// wake.go switches an off node on (#706, docs/node-power.md): the hub never
// connects to it (ARCH-5), it asks agents on the same network to broadcast a
// Wake-on-LAN packet. Which network a node is on, and its MAC addresses, come
// from the inventory its agent reported (agent_inventory), never from a second
// copy (ARCH-7).

// Why an off node cannot be switched on.
const (
	wakeNoMAC       = "no_mac"       // no wired interface and network known
	wakeNoNeighbour = "no_neighbour" // no connected agent on its network
)

const (
	// maxWakeMACs and maxWakeNeighbours bound the packets of one request
	// (ENG-6): the lists come from what agents reported.
	maxWakeMACs       = 4
	maxWakeNeighbours = 3
)

// lan is one network a server is directly on.
type lan struct {
	subnet netip.Prefix
	// gateway is the server's default gateway, "" when it has none. Two sites
	// often use the same private addresses; a different gateway tells them
	// apart.
	gateway string
}

// nodeNet is what a server's inventory says about its networks.
type nodeNet struct {
	macs []string // of the wired interfaces, for waking it
	lans []lan
}

// networkOf reads the networks of a server from its inventory. wired is true
// for the server to be woken: only a wired interface answers a magic packet,
// while any interface on the network can send one.
func networkOf(n *agentv1.InventoryNetwork, wired bool) nodeNet {
	var gateway, gatewayIf string
	for _, r := range n.GetRoutes() {
		if r.GetFamily() == "inet" && r.GetDestination() == "default" && r.GetGateway() != "" {
			gateway, gatewayIf = r.GetGateway(), r.GetInterface()
			break
		}
	}
	usable := map[string]bool{}
	var out nodeNet
	addMAC := func(s string) {
		hw, err := net.ParseMAC(s)
		if err != nil || len(hw) != 6 || slices.Equal(hw, make(net.HardwareAddr, 6)) {
			return
		}
		if m := hw.String(); len(out.macs) < maxWakeMACs && !slices.Contains(out.macs, m) {
			out.macs = append(out.macs, m)
		}
	}
	for _, i := range n.GetInterfaces() {
		switch i.GetKind() {
		case "ethernet", "bond", "vlan":
		case "wireless":
			if wired {
				continue
			}
		case "bridge":
			// The bridge of the machine's own network, not of its containers:
			// every container host has the same private bridge.
			if i.GetName() != gatewayIf {
				continue
			}
		default:
			continue
		}
		usable[i.GetName()] = true
		addMAC(i.GetMac())
	}
	for _, r := range n.GetRoutes() {
		if p, ok := inventory.ConnectedSubnet(r); ok && usable[r.GetInterface()] {
			out.lans = append(out.lans, lan{subnet: p, gateway: gateway})
		}
	}
	return out
}

// sharedSubnet returns a network both servers are on.
func sharedSubnet(a, b []lan) (netip.Prefix, bool) {
	for _, x := range a {
		for _, y := range b {
			if x.subnet == y.subnet && (x.gateway == y.gateway || x.gateway == "" || y.gateway == "") {
				return x.subnet, true
			}
		}
	}
	return netip.Prefix{}, false
}

// inventoryNetwork is the network section of the stored inventory, or nil.
func (h *Hub) inventoryNetwork(ctx context.Context, id string) *agentv1.InventoryNetwork {
	rec, found, err := h.loadInventory(ctx, id)
	if err != nil {
		h.log.Warn("cannot read the stored inventory", "agent", id, "err", err)
		return nil
	}
	if !found {
		return nil
	}
	var snap agentv1.InventorySnapshot
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(rec.json, &snap); err != nil {
		h.log.Warn("cannot read the stored inventory", "agent", id, "err", err)
		return nil
	}
	return snap.GetNetwork()
}

// wakeSender is one agent asked to send the packet, and on which network.
type wakeSender struct {
	agent  string
	subnet netip.Prefix
}

type wakeRequest struct {
	macs    []string
	senders []wakeSender
}

// wakePlan says what to send, or why the node cannot be switched on. Only an
// agent that reported it can send the packet is asked (UPD-2).
func (h *Hub) wakePlan(ctx context.Context, id string) (wakeRequest, string) {
	target := networkOf(h.inventoryNetwork(ctx, id), true)
	if len(target.macs) == 0 || len(target.lans) == 0 {
		return wakeRequest{}, wakeNoMAC
	}
	plan := wakeRequest{macs: target.macs}
	for _, a := range h.Agents() {
		if len(plan.senders) >= maxWakeNeighbours {
			break
		}
		if a.ID == id || a.UpdateOnly || !a.SupportsWakeOnLan {
			continue
		}
		if subnet, ok := sharedSubnet(target.lans, networkOf(h.inventoryNetwork(ctx, a.ID), false).lans); ok {
			plan.senders = append(plan.senders, wakeSender{agent: a.ID, subnet: subnet})
		}
	}
	if len(plan.senders) == 0 {
		return wakeRequest{}, wakeNoNeighbour
	}
	return plan, ""
}

// Wake implements PowerControl: sends Wake-on-LAN packets for an off node
// through connected neighbour agents (#706, ARCH-5). It returns once an agent
// sent them; the node then is "waking" until it connects or wakeLimit passes.
func (h *Hub) Wake(ctx context.Context, id, user string) error {
	deny := func(r *PowerRefusal) error {
		h.record(ctx, user, auth.EventNodePowerDenied, id, r.Audit, auth.CodeNodePowerDenied, "reason", r.Audit)
		return r
	}
	if !h.knownAgent(ctx, id) {
		return ErrAgentNotFound
	}
	busy := &PowerRefusal{Status: http.StatusConflict, Code: codePowerBusy, Msg: "this server is already being switched on", Audit: "busy"}
	h.power.mu.Lock()
	if h.power.busy[id] {
		h.power.mu.Unlock()
		return deny(busy)
	}
	h.power.busy[id] = true
	h.power.mu.Unlock()
	defer func() {
		h.power.mu.Lock()
		delete(h.power.busy, id)
		h.power.mu.Unlock()
	}()

	switch st, _ := h.PlannedState(id); st.State {
	case PowerOff, PowerWakeTimeout:
	case PowerWaking:
		return deny(busy)
	default:
		return deny(&PowerRefusal{Status: http.StatusConflict, Code: codePowerNotOff, Msg: "only a server that is off can be switched on", Audit: "not_off"})
	}
	plan, reason := h.wakePlan(ctx, id)
	switch reason {
	case wakeNoMAC:
		return deny(&PowerRefusal{Status: http.StatusConflict, Code: codePowerNoMAC, Msg: "this server has not reported a wired network interface", Audit: reason})
	case wakeNoNeighbour:
		return deny(&PowerRefusal{Status: http.StatusConflict, Code: codePowerNoNeighbour, Msg: "no connected server on the same network can send Wake-on-LAN", Audit: reason})
	}
	h.record(ctx, user, auth.EventNodeWakeRequested, id, PowerWake, auth.CodeNodePowerRequested, "action", PowerWake)

	// The wake is noted before the packets leave: the node may connect before
	// the answers come back.
	h.setWake(id, user, h.power.now())
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	sent, failure := false, ""
	for _, s := range plan.senders {
		for _, mac := range plan.macs {
			res, err := h.agents.sendCommand(cctx, s.agent, &agentv1.Command{
				Kind: &agentv1.Command_WakeOnLan{WakeOnLan: &agentv1.WakeOnLan{MacAddress: mac, Subnet: s.subnet.String()}},
			})
			switch {
			case err != nil:
				failure = err.Error()
			case !res.GetSuccess():
				failure = res.GetError()
			default:
				sent = true
			}
		}
	}
	if !sent {
		h.setWake(id, "", time.Time{})
		h.recordWake(ctx, user, id, "failed")
		return &PowerRefusal{Status: http.StatusBadGateway, Code: codePowerFailed, Msg: failure, Audit: "failed"}
	}
	h.recordWake(ctx, user, id, "accepted")
	return nil
}

// setWake notes (or with a zero time, forgets) a wake request of an off node.
func (h *Hub) setWake(id, by string, at time.Time) {
	h.power.mu.Lock()
	if s, ok := h.power.planned[id]; ok {
		s.WakeBy, s.WakeAt, s.WakeReported = by, at, false
	}
	h.power.mu.Unlock()
	h.persistPower(id)
}
