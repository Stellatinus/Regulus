// Package gpu reads the utilisation and video memory of a machine's dedicated
// GPUs (#1205): AMD from the amdgpu files under sysfs, NVIDIA with a fixed
// nvidia-smi query. The agent's units hide the device nodes (PrivateDevices),
// which nvidia-smi needs, so on a packaged installation the query runs in the
// unified root helper as the read operation gpu.read, which takes nothing from
// the request (ARCH-3, ARCH-4); where there is no helper the agent runs it
// itself. A reading that hangs is left behind and no second one is started.
//
// It does not measure integrated GPUs or GPUs of other vendors, load any
// driver, change any setting of a card, or keep a history.
package gpu
