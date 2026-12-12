package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

// DiskLayerRecord is one block device or partition in a server's storage stack (#672).
type DiskLayerRecord struct {
	Name           string   `json:"name"`
	Kind           string   `json:"kind"`
	SizeBytes      uint64   `json:"size_bytes"`
	Parent         string   `json:"parent,omitempty"`
	Slaves         []string `json:"slaves,omitempty"`
	Holders        []string `json:"holders,omitempty"`
	DiskKey        string   `json:"disk_key,omitempty"`
	DmName         string   `json:"dm_name,omitempty"`
	RaidLevel      string   `json:"raid_level,omitempty"`
	RaidState      string   `json:"raid_state,omitempty"`
	RaidDegraded   bool     `json:"raid_degraded,omitempty"`
	RaidRebuildPct int32    `json:"raid_rebuild_pct,omitempty"`
	FsType         string   `json:"fs_type,omitempty"`
	MountPoint     string   `json:"mount_point,omitempty"`
	FsSizeBytes    uint64   `json:"fs_size_bytes,omitempty"`
	FsFreeBytes    uint64   `json:"fs_free_bytes,omitempty"`
	FsTotalInodes  uint64   `json:"fs_total_inodes,omitempty"`
	FsFreeInodes   uint64   `json:"fs_free_inodes,omitempty"`
}

// DiskFreeSpace is the honest free-space breakdown for a physical disk (#672).
// Only reported when the disk is not part of a multi-disk RAID or LVM/dm pool.
type DiskFreeSpace struct {
	Key                 string `json:"key"`
	Device              string `json:"device"`
	FreeBytes           uint64 `json:"free_bytes"`
	UnallocatedBytes    uint64 `json:"unallocated_bytes"`
	FilesystemFreeBytes uint64 `json:"filesystem_free_bytes"`
}

// DiskLayersJSON is the response of GET /api/agents/{id}/disk-layers and
// the inventory.disk_layers plugin bridge operation.
type DiskLayersJSON struct {
	Agent     string            `json:"agent"`
	Layers    []DiskLayerRecord `json:"layers"`
	FreeSpace []DiskFreeSpace   `json:"free_space,omitempty"`
}

// DiskLayerSource serves the latest storage layers of each server.
type DiskLayerSource interface {
	AgentDiskLayers(ctx context.Context, agentID string) (DiskLayersJSON, error)
}

type diskLayersStore struct {
	mu     sync.RWMutex
	byNode map[string][]*agentv1.BlockDevice
}

func (s *diskLayersStore) set(agentID string, layers []*agentv1.BlockDevice) {
	if s == nil || agentID == "" {
		return
	}
	cp := make([]*agentv1.BlockDevice, len(layers))
	copy(cp, layers)
	s.mu.Lock()
	if s.byNode == nil {
		s.byNode = map[string][]*agentv1.BlockDevice{}
	}
	s.byNode[agentID] = cp
	s.mu.Unlock()
}

func (s *diskLayersStore) get(agentID string) []*agentv1.BlockDevice {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.byNode[agentID]
}

// AgentDiskLayers returns the latest block layers of agentID, linked to the
// physical disks' identity keys (#148) when known.
func (h *Hub) AgentDiskLayers(ctx context.Context, agentID string) (DiskLayersJSON, error) {
	raw := h.agents.layers.get(agentID)
	disks, err := h.AgentDisks(ctx, agentID)
	if err != nil {
		return DiskLayersJSON{}, err
	}
	return buildDiskLayersJSON(agentID, raw, disks), nil
}

func buildDiskLayersJSON(agentID string, raw []*agentv1.BlockDevice, disks []DiskRecord) DiskLayersJSON {
	diskByDev := map[string]DiskRecord{}
	for _, d := range disks {
		if d.Present && d.Identifiable && d.Device != "" {
			diskByDev[d.Device] = d
		}
	}
	layers := make([]DiskLayerRecord, 0, len(raw))
	for _, b := range raw {
		rec := DiskLayerRecord{
			Name:           b.GetName(),
			Kind:           b.GetKind(),
			SizeBytes:      b.GetSizeBytes(),
			Parent:         b.GetParent(),
			Slaves:         b.GetSlaves(),
			Holders:        b.GetHolders(),
			DmName:         b.GetDmName(),
			RaidLevel:      b.GetRaidLevel(),
			RaidState:      b.GetRaidState(),
			RaidDegraded:   b.GetRaidDegraded(),
			RaidRebuildPct: b.GetRaidRebuildPct(),
			FsType:         b.GetFsType(),
			MountPoint:     b.GetMountPoint(),
			FsSizeBytes:    b.GetFsSizeBytes(),
			FsFreeBytes:    b.GetFsFreeBytes(),
			FsTotalInodes:  b.GetFsTotalInodes(),
			FsFreeInodes:   b.GetFsFreeInodes(),
		}
		if d, ok := diskByDev[rec.Name]; ok {
			rec.DiskKey = d.Key
		} else if rec.Parent != "" {
			if d, ok := diskByDev[rec.Parent]; ok {
				rec.DiskKey = d.Key
			}
		}
		layers = append(layers, rec)
	}
	free := computeFreeSpace(layers, disks)
	return DiskLayersJSON{Agent: agentID, Layers: layers, FreeSpace: free}
}

func computeFreeSpace(layers []DiskLayerRecord, disks []DiskRecord) []DiskFreeSpace {
	byParent := map[string][]DiskLayerRecord{}
	var rootByDev = map[string]DiskLayerRecord{}
	for _, l := range layers {
		if l.Kind == "disk" {
			rootByDev[l.Name] = l
		}
		if l.Parent != "" {
			byParent[l.Parent] = append(byParent[l.Parent], l)
		}
	}
	var out []DiskFreeSpace
	for _, d := range disks {
		if !d.Present || !d.Identifiable {
			continue
		}
		root, ok := rootByDev[d.Device]
		if !ok || len(root.Holders) > 0 {
			continue // disk itself is held by RAID/LVM/dm
		}
		parts := byParent[d.Device]
		if len(parts) == 0 {
			if root.MountPoint != "" {
				out = append(out, DiskFreeSpace{
					Key:                 d.Key,
					Device:              d.Device,
					FreeBytes:           root.FsFreeBytes,
					FilesystemFreeBytes: root.FsFreeBytes,
				})
			}
			continue
		}
		honest := true
		var partSum, fsFree uint64
		for _, p := range parts {
			if len(p.Holders) > 0 {
				honest = false
				break
			}
			partSum += p.SizeBytes
			if p.MountPoint != "" {
				fsFree += p.FsFreeBytes
			}
		}
		if !honest {
			continue
		}
		var unalloc uint64
		if root.SizeBytes > partSum {
			unalloc = root.SizeBytes - partSum
		}
		out = append(out, DiskFreeSpace{
			Key:                 d.Key,
			Device:              d.Device,
			FreeBytes:           unalloc + fsFree,
			UnallocatedBytes:    unalloc,
			FilesystemFreeBytes: fsFree,
		})
	}
	return out
}

func agentDiskLayersHandler(src DiskLayerSource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if src == nil {
			http.NotFound(w, r)
			return
		}
		body, err := src.AgentDiskLayers(r.Context(), r.PathValue("id"))
		if err != nil {
			http.Error(w, "could not read the disk layers", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(body)
	}
}
