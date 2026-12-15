package hub

import (
	"context"
	"encoding/json"

	"github.com/CodexCircle/Regulus/internal/plugin"
	"github.com/CodexCircle/Regulus/internal/store"
)

// Pins of plugins (#517) live in the settings table, like the update policy of
// apps (#845): they survive a restart and travel with the database. The mutex
// serializes read-modify-write of the one JSON object.
const settingPluginPins = "plugins.pins"

type hubStorePins struct{ h *Hub }

func (p hubStorePins) Pinned(ctx context.Context, id string) (string, bool, error) {
	pins, err := p.h.pluginPins(ctx)
	if err != nil {
		return "", false, err
	}
	v, ok := pins[id]
	return v, ok, nil
}

func (p hubStorePins) Pin(ctx context.Context, id, version string) error {
	p.h.pluginPinsMu.Lock()
	defer p.h.pluginPinsMu.Unlock()
	pins, err := p.h.pluginPinsLocked(ctx)
	if err != nil {
		return err
	}
	pins[id] = version
	return p.h.savePluginPinsLocked(ctx, pins)
}

func (p hubStorePins) Unpin(ctx context.Context, id string) error {
	p.h.pluginPinsMu.Lock()
	defer p.h.pluginPinsMu.Unlock()
	pins, err := p.h.pluginPinsLocked(ctx)
	if err != nil {
		return err
	}
	delete(pins, id)
	return p.h.savePluginPinsLocked(ctx, pins)
}

func (h *Hub) pluginPins(ctx context.Context) (map[string]string, error) {
	h.pluginPinsMu.Lock()
	defer h.pluginPinsMu.Unlock()
	return h.pluginPinsLocked(ctx)
}

func (h *Hub) pluginPinsLocked(ctx context.Context) (map[string]string, error) {
	pins := map[string]string{}
	raw, ok, err := h.setting(ctx, settingPluginPins)
	if err != nil {
		return nil, err
	}
	if !ok {
		return pins, nil
	}
	if err := json.Unmarshal([]byte(raw), &pins); err != nil {
		h.log.Warn("the stored plugin pins cannot be read; treating none as pinned", "err", err)
		return map[string]string{}, nil
	}
	if pins == nil {
		pins = map[string]string{}
	}
	return pins, nil
}

func (h *Hub) savePluginPinsLocked(ctx context.Context, pins map[string]string) error {
	b, err := json.Marshal(pins)
	if err != nil {
		return err
	}
	return h.putSetting(ctx, settingPluginPins, string(b))
}

// storeNeeds converts the manifest's needs to the store's type for the
// catalogue (#518).
func storeNeeds(ns []plugin.Need) []store.Need {
	out := make([]store.Need, 0, len(ns))
	for _, n := range ns {
		out = append(out, store.Need{Capability: n.Capability, Optional: n.Optional})
	}
	return out
}

var _ store.PinStore = hubStorePins{}
