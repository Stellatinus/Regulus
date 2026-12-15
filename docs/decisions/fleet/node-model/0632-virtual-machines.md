# Virtual machines: build them after 1.0, as a resource of the host's agent (#632)

- **Status:** decided
- **Issues:** #632, #300
- **Date:** 2026-12-14
- **Principles:** NODE-1, NODE-3, ARCH-5, ARCH-4, SEC-4, SEC-8, ECO-5, UPD-4, ENG-1
- **Supersedes:** [Virtual machines: do not build, for now (#300)](0300-virtual-machines-do-not-build-now.md)

The maintainer approved the proposal of #632 with these changes:

- **A VM is not a node.** The host's agent creates and controls it; no agent is installed inside the guest. The hub reaches the VM through the host, like a container. This keeps one agent per machine and no new inbound port (NODE-1, NODE-3, ARCH-5).
- **Backend: libvirt with KVM**, one manager of the list of #286. Observe first; then start, stop and delete, and the console; then create from a signed image. The order is fixed.
- **The console is the only way to see and type inside the VM in v1.** VNC or serial, carried by the host's agent and proxied by the hub; the libvirt VNC port is never exposed. No guest agent, no commands and no files inside the guest in v1.
- **No hardware passthrough** (GPU, PCIe, USB) in the initial scope. Nested virtualization is detected and shown, with a warning.
- **The work stays in the Backlog** and starts only after the first stable release (`1.0.0`). The implementation issues are listed in [the design](../../../virtual-machines.md#order-of-the-work-and-the-implementation-issues); none has a milestone yet.
- **The model is a record under the host**, with the libvirt UUID as its id. A host that is offline shows the last record as not reported; a cloned host does not adopt the original's VMs; a VM Regulus did not create is shown, not managed beyond start and stop (ECO-5, UX-2).
- **Guards.** Start and stop are level 1 (`vms.control`); the console is level 2 (`vms.console`, step-up); create is level 2 (`vms.manage`, step-up); delete is level 3 (`vms.manage`, typed name, 60-second delay, no API token). Every action is audited (SEC-4, SEC-5).
- **Images are verified on the exact bytes** against a pinned identity, from a signed catalog; no URL or path comes from a request (SEC-8).
- **The API grows by addition.** The VM fields and endpoints are add-only, and a host that does not report shows "not reported", never an empty list that looks like "no VMs" (UPD-4).

**Rejected:** an agent inside the VM (it would make the VM a node and double the agents); a direct VNC connection from the browser to the host (it would expose a port and bypass the hub); guest commands and file copy in v1 (they need a guest agent, which is the thing this design avoids); hardware passthrough in the initial scope; building before the first stable release.

**Not verified on a real machine.** Nothing is implemented, so there is nothing to run yet. The `[Test]` issue is opened with the first implementation issue (ENG-1).
