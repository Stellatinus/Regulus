# GPU telemetry: dedicated GPUs only, NVIDIA read through the root helper (#1205)

- **Status:** partly done
- **Issues:** #1205, #613
- **Date:** 2026-12-24
- **Principles:** ARCH-3, ARCH-4, ENG-1, ENG-6, UPD-2, UPD-6, UX-2

A node with a dedicated GPU reports its utilisation and video memory (`MetricsReport.gpus`, add-only), and the node window draws a GPU card for it. The code is `internal/gpu`.

- **Dedicated only.** NVIDIA cards as `nvidia-smi` lists them; AMD cards of the `amdgpu` driver that have no northbridge voltage sensor (`vddnb`, only APUs have it) and name the maker of their memory (`mem_info_vram_vendor`). The size of the memory is not used: an APU can be given many gigabytes. A card that cannot be told apart is left out. Intel and other GPUs are not read.
- **NVIDIA through the unified root helper** (`gpu.read`, level read, fixed arguments, nothing from the request). The agent's and the hub's units have `PrivateDevices=true`, which hides `/dev/nvidia*`, so `nvidia-smi` cannot work inside them. **Rejected:** loosening the units, which would give the network-facing services the driver's device nodes and would weaken existing installations on upgrade (UPD-6).
- **A hung driver** delays one report by two seconds at most and no second query is started while one is stuck.
- **One card.** With several GPUs it shows the busiest one (value, name, memory and line).
- **An older agent** sends no GPU, and the card is not drawn: the report cannot tell "no dedicated GPU" from "not reported", so nothing is claimed either way (UX-2).
- **An updated installation** gets the operation with the new executable; the helper's units are written by `host-sync` where they are missing. A helper already running keeps the old executable until it restarts, and until then NVIDIA cards are not reported.

**Not verified:** unit tests with synthetic sysfs files and a test helper only; not run on any machine with a GPU.
