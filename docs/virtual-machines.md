# Virtual machines (#632)

**Status: design agreed on 2026-12-14; nothing here is implemented.** The maintainer approved the proposal with the changes below, and the work stays in the **Backlog** until after the first stable release (`1.0.0`). This page replaces the "do not build, for now" decision of [#300](decisions/fleet/node-model/0300-virtual-machines-do-not-build-now.md) with a design that can be built later; the decision is [0632-virtual-machines.md](decisions/fleet/node-model/0632-virtual-machines.md).

## The rule: a VM is not a node

A **virtual machine** is a guest operating system run by **libvirt with KVM** on a server. The machine that hosts it creates and controls it, so **no agent is installed inside the VM**. The VM is a resource of the host's agent, like a container, and the hub reaches it through that agent (NODE-1, NODE-3, ARCH-5).

- A VM is **not a node**: it has no agent, no certificate, no role and no entry in the Nodes list.
- A VM is **not a container**: it runs its own kernel and operating system, with its own disks and network interface.
- The host is a normal server with an agent. If the host is offline, its VMs are **not reported**, never "stopped" or "ok" (UX-2).

## What the administrator can do, in order

The maintainer fixed the order of the work:

1. **Observe.** List the VMs of a host, their state, vCPU, memory, disks, network interfaces and whether a console is available. Read only.
2. **Start, stop and delete, and open the console.** Start and stop are reversible; delete is level 3; the console is the VM's screen and keyboard.
3. **Create** a VM from an ISO or a cloud image of a signed catalog.

Nothing of step 2 or 3 is built before step 1 works on a real host.

## The model

A VM is a **record under its host server**, not a node:

| Field | What it is |
|---|---|
| `id` | The libvirt domain UUID. It is stable across a reconnect of the host and is never chosen by a request. |
| `host` | The id of the server whose agent controls the VM. |
| `name` | The name the administrator sees; it may be changed without changing the id. |
| `state` | `running`, `stopped`, `paused`, `crashed`, or `unknown` when the host has not reported. |
| `vcpus`, `memory` | What the domain is configured with, and what it uses now when libvirt reports it. |
| `disks` | The libvirt volumes of the domain, with their size and storage pool. |
| `networks` | The interfaces and the libvirt network or bridge they use. |
| `console` | `vnc` or `serial`, and whether it is available now. |
| `image` | The catalog entry the VM was created from, when it was created by Regulus. |
| `created_at`, `updated_at` | When Regulus first saw it and when it last changed. |

- **When the host is offline**, the hub keeps the last record and shows it as **not reported**, with the time of the last report. It never shows the last state as current (UX-2).
- **When the host is cloned**, the clone has a new server id. Its VMs are discovered as new records; Regulus does not adopt them into the original host. A VM that was cloned with the host is a different VM with a different libvirt UUID.
- **When the host is moved** (a new address, the same server id), the records stay with it. If the server id changes, the administrator enrolls it again and the VMs are discovered again; nothing is adopted automatically (UPD-6, ECO-5).
- A VM that Regulus did not create is **shown, not managed** beyond start and stop, as for a container it did not create (ECO-5). Delete and create are offered only for a VM Regulus created.

## Backend and privilege

- **Backend: libvirt with KVM**, one manager of the list of [#286](managers-and-apps.md). It is detected on the host: the libvirt service is active, the `virsh` client is present, and `/dev/kvm` exists. A host without `/dev/kvm` shows the manager as **unavailable**, with the reason; it offers no create and no start.
- **Observe without root where libvirt allows it.** The agent reads the domain list and the domain information through the read-only libvirt connection; where the socket needs root, it goes through the root helper of [#60](https://github.com/Stellatinus/Regulus/issues/60).
- **Changing is a closed list of fixed operations** (ARCH-4): `vm.start`, `vm.stop`, `vm.delete`, `vm.console`. A request names the VM id and the operation, never a command, a path, a disk or a network. The helper checks the id against the libvirt domains it can see.
- **Guards** follow the model of [#287](managers-and-apps.md#the-model-of-managers-and-backends-287):
  - **Start and stop** are level 1: the `vms.control` permission and an audit entry.
  - **Console** is level 2: `vms.console`, step-up, and an audit entry when it opens and closes. It can give a person the guest's keyboard, so it is treated as a sensitive action (SEC-4).
  - **Delete** is level 3: `vms.manage`, step-up, the VM's name typed, a delay of 60 seconds that can be cancelled, and never an API token (SEC-4, SEC-5).
  - **Create** is level 2: `vms.manage`, step-up, and an audit entry. It consumes the host's resources but destroys nothing.

## The console

**In v1 the console is the only way to see and type inside the VM.** It is the VM's screen and keyboard, over **VNC or serial**, and it is carried by the host's agent and the hub:

```
browser  --WSS-->  hub  --agent stream-->  agent  --local socket-->  libvirt (VNC or serial)
```

- The libvirt VNC port is **never exposed** on the host's network and never opened in the firewall. The hub proxies the console; the browser never connects to the host directly (ARCH-5, SEC-10).
- The console needs `vms.console` and a recent proof of the password. It is audited when it opens and when it closes, with the user, the VM and the time.
- A console session has an idle timeout and a bound per user and per VM; the hub refuses a new one over the bound (ENG-6).
- **No guest agent in v1.** `qemu-guest-agent` is not required and is not used: no commands, no file copy and no guest shutdown through it. A guest that needs a shell gets it from its own console, not from Regulus.
- A VM with no console configured shows the console as unavailable, with the reason; it is not an error.

## Images

- A VM is created from an **image in a signed catalog**, like an app or a plugin: an id, a URL, a SHA-256, a signature, a size, the operating system and the version. The exact bytes are verified before they are used (SEC-8).
- The catalog is a source with a pinned identity, as for plugins and apps. The official source is chosen later; a custom source is added by an administrator with its own pinned identity.
- **No URL and no path come from a request.** The request names an image id; the helper resolves it from the catalog it verified and writes it into the host's libvirt storage pool.
- **v1 creates from an ISO or a cloud image** of the catalog. A **template** (a preconfigured disk) and an upload of the administrator's own ISO are later steps, with their own decision: an uploaded file is a path and a size the helper must bound.
- Images are kept in a directory Regulus owns under the libvirt storage pool. Removing an image that a VM uses is refused.

## Disks and networks

- **v1 uses the libvirt default storage pool and the default NAT network.** A disk is a libvirt volume of a size the administrator chooses within a bound; the request never names a host path. A VM gets one network interface on the default network, with NAT; no bridged interface and no host device.
- **Later, the managers own the rest:** the storage manager ([#293](managers-and-apps.md#storage-and-volumes-293)) for volumes and mounts, the firewall manager ([#290](managers-and-apps.md#firewall-290)) for networks and published ports, the backup manager ([#295](managers-and-apps.md#backup-of-a-servers-data-295)) for the VM disks, and the redundancy of [#113](https://github.com/Stellatinus/Regulus/issues/113) for their copies. A VM disk is not backed up in v1; the page says so.
- **No hardware passthrough in the initial scope.** A GPU or a PCIe device is not passed to a VM. USB passthrough, audio, UEFI variables and a TPM are later, each with its own decision.
- **Nested virtualization** is detected and shown. A host that is itself a VM may offer it; the page warns that performance is not guaranteed. It is not refused.

## Access, permissions and audit

| Permission | What it allows | Default roles |
|---|---|---|
| `vms.read` | See the VMs of a server and their state | admin, operator, viewer |
| `vms.control` | Start and stop a VM | admin, operator |
| `vms.console` | Open the console of a VM | admin, operator |
| `vms.manage` | Create and delete a VM | admin |

- A custom role may hold any of them. The hub checks every request; the dashboard only hides what a person cannot use (SEC-10, UX-3).
- **Audit events:** `vm_created`, `vm_started`, `vm_stopped`, `vm_deleted`, `vm_console_opened`, `vm_console_closed`, and `vm_denied` with the reason. The audit records the VM id, the host and the user, never the console's content (SEC-12).
- **API tokens** may start and stop a VM if their owner holds `vms.control`, and never open a console, create or delete one: those need step-up, which a token cannot replace (SEC-5).

## Dashboard, API, console and language

- **Dashboard:** a **Virtual machines** section on the server page, next to the other managers. It lists each VM with its state, vCPU, memory and disks; a **Console** button; **Start**, **Stop** and **Delete** with the guards above; and **Create** when the host is ready. A host without `/dev/kvm` shows the section as unavailable, with the reason.
- **API:** `GET /api/agents/{id}/vms`, `GET /api/agents/{id}/vms/{vmid}`, `POST .../start`, `POST .../stop`, `DELETE .../{vmid}`, `POST .../{vmid}/console` (a one-time ticket) and the console WebSocket. The fields are add-only (UPD-4).
- **Console (CLI):** `regulus vms list` and `regulus vms show` are read-only in v1. Start, stop, delete and create stay in the dashboard and the API until the console has a way to ask for step-up; that is a later issue.
- **Language:** every text is in English and Italian in the dashboard catalogs and in `internal/console/strings.go` (UX-1). The Italian word is *macchina virtuale* (VM), and the console is *console della VM*.

## Order of the work and the implementation issues

All of these are **Backlog**, after `1.0.0`; none has a milestone yet. Each is one pull request and closes one issue.

1. **Observe the VMs of a host.** The libvirt detection, the read-only domain list and the record in the hub, with the "not reported" state when the host is offline. *Done when:* a host with two VMs shows both with state, vCPU, memory and disks; a host without `/dev/kvm` shows the manager unavailable with the reason; an offline host shows the last record as not reported; the API and the dashboard section are in English and Italian.
2. **Start and stop a VM.** The two fixed operations, the `vms.control` permission, the audit entries and the buttons. *Done when:* start and stop work on a real host; a person without `vms.control` sees no buttons and the API refuses; the audit log has `vm_started` and `vm_stopped`.
3. **Delete a VM.** The level 3 guard: typed name, 60-second delay, no API token, and the disks removed only when the administrator chooses. *Done when:* delete asks for the name and the delay, can be cancelled, removes the domain and the chosen disks, and writes `vm_deleted`; an API token is refused.
4. **The console.** The one-time ticket, the WebSocket proxy, `vms.console`, step-up, the idle timeout and the audit entries. *Done when:* the console of a running VM opens in the dashboard through the hub, the VNC port is not reachable from another machine, a person without `vms.console` is refused, and `vm_console_opened` and `vm_console_closed` are in the audit log.
5. **Create from a signed image.** The catalog, the verification, the storage pool and the create form. *Done when:* a VM is created from an ISO and from a cloud image of the catalog, a tampered image is refused, no URL or path comes from the request, and `vm_created` is in the audit log.
6. **`[Test]` on a real host.** A host with KVM, two VMs, a console, a delete and a create, in English and Italian. *Done when:* every step above ran on a real host and the result is written in the issue.

## Verification

When the first implementation ships, these lines go into [Verified systems](verified-systems.md):

- **Advanced:** on a host with `/dev/kvm`, the Virtual machines section lists the VMs with their state and resources; a host without `/dev/kvm` says why it cannot; an offline host shows the last record as not reported; start and stop work; the console opens through the hub and the VNC port is not reachable from another machine; a person without the permission sees no action; in English and Italian.
- **Complete:** all of the Advanced line, plus: delete asks for the name and the 60-second delay, can be cancelled and removes the chosen disks; create from a signed ISO and a cloud image works and a tampered image is refused; an API token cannot open a console, create or delete; the audit log has every event; a host that is itself a VM shows nested virtualization with its warning.

The matching `[Test]` issue is opened with the first implementation issue, not with this design: nothing is built yet, so there is nothing to run (ENG-1).

## What is not decided here

- The official image catalog and its signer.
- Templates, snapshots, live migration, clones and a VM image builder.
- Bridged networks, VLANs, published ports and the firewall rules of a VM.
- Backup and redundancy of VM disks.
- GPU, PCIe and USB passthrough, audio, UEFI variables and a TPM.
- Quotas per host and per user.
- A guest agent and commands or files inside the guest.

Each of these needs its own decision before code (ENG-3).
