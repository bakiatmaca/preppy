# Session Restore — Whiteboard

> Fedora 45 · GNOME 51 · Wayland · Test VM kernel 7.3.8 · Hobby project (later on GitHub)
> Last updated: 14 December 2026 · Status: **Design / exploration**

---

## Project name
Preppy

## 🎯 Goal

To open the applications I opened by hand **from scratch, in the same order, in the same place and, if it does not need a process, in the same initial state**, even after a cold boot.

- ❌ Not a runtime snapshot (nothing like a VM snapshot)
- ✅ A **reopening recipe**: what is recorded is a template
- "Opened by hand" = an application that has a NORMAL window on screen when the recording stops (K10)

## 🧭 Design principles

| # | Principle |
|---|---|
| 1 | **Record the result, not the cause.** Not the input history, but the net state (window + process context) |
| 2 | **Information comes only from stable layers:** the compositor, the kernel (`/proc`), freedesktop standards |
| 3 | **No application-specific code.** If application knowledge is needed, a rule kept as *data* (produced by an LLM if needed) |
| 4 | **The LLM is a compiler, not an interpreter.** The plan is produced once, approved, then runs deterministically |
| 5 | **Graceful degradation.** No layer's failure stops the restore; in the worst case the application opens in the right place with its default state |
| 6 | **Nothing irreversible is done automatically** |

---

## 🏗️ Components

```mermaid
flowchart LR
  subgraph Shell["GNOME Shell (Mutter)"]
    EXT["Thin extension (GJS)<br/>reading + placement"]
  end
  subgraph User["User session"]
    D["Go daemon<br/>(systemd user service)"]
    CLI["CLI"]
    LLM["llama-server<br/>(optional, child process)"]
    STORE[("Snapshots · plans<br/>rule store · eval set")]
  end
  K["Kernel<br/>/proc · cgroup"]
  DC["Mutter DisplayConfig<br/>(D-Bus)"]
  EXT <-- "D-Bus (versioned API)" --> D
  CLI --> D
  D --> K
  D --> DC
  D <-- "OpenAI-compatible HTTP" --> LLM
  D --> STORE
```

| Component | Responsibility | Note |
|---|---|---|
| **Extension (GJS)** | A one-shot window read (its own `GetWindows`: list, geometry, monitor, workspace, state, focus, stacking order, pid/AppID, `stable_sequence`); window placement. **No event subscription** (K12) | Must be kept thin. Needs maintenance on every GNOME release. The only source of window data: `org.gnome.Shell.Introspect` cannot be used from outside (Spike 2). A code change is loaded only in a new shell process (the ESM is imported once; `ReloadExtension` does not work) → an extension update requires the user to log out and back in (Spike 03a) |
| **Daemon (Go)** | All the logic: recording, normalization, resolution, plan, execution | A **separate package** from the extension (EGO rule: an extension cannot contain binaries). The monitor topology and the raw EDID can be read without the extension: `org.gnome.Mutter.DisplayConfig` (`GetCurrentState`, `GetResources`; no access denied) or sysfs (Spike 03b) |
| **llama-server** | Only for Layer 1; starts when needed, shuts down when the work is done | Zero RAM when idle |
| **Store** | Snapshots (Start/Stop, JSON), plans, rules, evaluation set | Versioned schema |

---

## 🔁 Pipeline

```mermaid
flowchart LR
  A["A · Infrastructure"] --> B["B · Recording<br/>Start / Stop snapshots"]
  B --> C["C · Normalization<br/>net result"]
  C --> D0{"D · Layer 0<br/>resolved?"}
  D0 -- yes --> E["E · Plan + confirmation"]
  D0 -- no --> D1["Layer 1 · LLM<br/>man + grammar + validator"]
  D1 -- passed --> E
  D1 -- failed --> F["Open without in-application state"]
  F --> E
  E --> P["Pre-check<br/>continue / cancel"]
  P --> R["Restore"]
```

### A · Infrastructure
- Extension ↔ daemon D-Bus contract + **protocol version**
  - **Required:** after a package update, the new daemon works with the old extension until the user logs out and back in (Spike 03a). The daemon must know the oldest protocol version it supports; on a mismatch, graceful degradation (Principle 5) + a "log out and log back in" notice
- **Detecting a shell restart:** window ids and `stable_sequence` are specific to the shell process (if the shell restarts, seq starts from 1 and the id base is chosen randomly again; Spike 04). At Start, gnome-shell's `(pid, starttime)` is kept; if it differs at Stop, the recording counts as invalid and the user is told

### B · Recording (Start → Stop)

**Model: two snapshots (K12).** No events are listened to during the recording.

- **Start:** the current window ids (`get_id()`) + gnome-shell `(pid, starttime)`
- **Stop:** all windows are read at once → K10 filter → difference with the ids from Start → opening order with `stable_sequence` → stacking order with `sort_windows_by_stacking()` → process context from `/proc/<pid>` at that moment (only for the pids of the remaining windows)
- **Verified (Spike 04):** `stable_sequence` is a single display-wide monotonic counter (a documented contract in mutter); `get_id()` is not reused within the same shell process; the Start/Stop difference is the same as the expected set
- **Definition of "opening order":** mutter's `MetaWindow` creation order (Wayland: the moment the `xdg_toplevel` is created; X11: the map moment). Not the order in which processes start: an application that starts earlier but opens its window later is ordered later
- `list_all_windows()` returns unordered → sorting in the daemon (by seq)
- **Known limitation:** a real unmap/remap (the application hiding the window and showing it again) produces a new `MetaWindow` = a new id and seq (source; not verified). A window open before Start that is hidden and shown during the recording counts as "new" → it shows up on the E · confirmation screen, and the user can remove it. Minimize and workspace switching do not change the identity (Spike 03b)

**From the compositor (at Stop):** window list, frame rect, monitor, workspace, state, title, focus, stacking order, pid, AppID, `stable_sequence`. Every item in the list can be read from the extension; except the raw EDID (Spike 03b, API table in `03b-windows/RESULT.md`)
**From the kernel (at Stop, for the window's pid):** exe, argv, cwd, cgroup unit, tty, foreground process group (`tpgid`), parent chain
**From Mutter DisplayConfig (daemon, without the extension):** monitor topology, connector + vendor/product/serial

- **The application to record is window-based (K10):** an AppID with a NORMAL window without `transient_for`. The process side only provides the **context** of that window
  - Reason (Spike 2): for applications started through D-Bus, the user opening it, the Overview search starting it and another application starting it leave exactly the same trace on the process/systemd side
  - Opening a new window in the same process (Ctrl+N, "New Window") leaves **no trace at all** on the process side; windows are told apart only in the compositor
- **The AppID is kept in two fields:** the WindowTracker `.desktop` id + `gtk_application_id`. The `window:<N>` form is temporary (the fields are not filled yet). `wm_class` changes with the client type (Wayland `org.gnome.TextEditor`, X11 `gnome-text-editor`) → not used as an identity (Spike 03b)
- **The K10 filter** is applied at Stop (the fields are filled). A dialog can come from another process (Save → Nautilus or `xdg-desktop-portal-gtk`); without the filter that process would count as "opened by hand". In-application libadwaita dialogs do not create a window in the compositor (Spike 03b)
- Process identity = `(pid, starttime)` or a pidfd
- Environment variables: **allowlist only**. `XDG_ACTIVATION_TOKEN` has low value: it is in `environ` only on the gnome-shell spawn path; on Wayland it cannot be read from the window (`get_startup_id()` is null). A match with the window only through the pid (Spike 2, 03b)
- Secrets are **masked** before being written to disk (argv, title)
- Serial devices are mapped to their `/dev/serial/by-id/` path
- **The systemd unit name is not a criterion for the distinction, only an AppID hint.** Observed forms (Spikes 1-2):
  - `app-gnome-<AppID>-<PID>.scope`: launched directly by gnome-shell (not DBusActivatable) **and** gnome-session autostart. The only difference is the description text ("…by gnome-shell" / "…by gnome-session-service")
  - `dbus-:<bus-id>-<BusName>@<N>.service`: D-Bus activation (user, search, another application, session services). `<bus-id>` is not fixed (`:1.2`, `:1.20`), `@N` is a dbus-broker counter (not an application identity). The parent is always `systemd --user`
  - `ptyxis-spawn-<UUID>.scope`: the terminal shell. GUI applications launched from the terminal do not get their own unit; they stay here
  - A fixed `.service` (e.g. `gnome-software.service`, `obex.service`)
- The scope unit is created **after** the process starts (verified, 29-52 ms). Not a problem, since it is read at Stop

**Deferred (v2, if live monitoring is wanted; K8):** the event model. What is known is kept:
- The proc connector works unprivileged; the events are system-wide (a user filter in memory, required as the first step); the acknowledgement must be awaited with a timeout; a polling fallback is needed (Spike 1)
- In window events the recording moment is `shown` on Wayland, `window-created` on X11; `shown` repeats → deduplication with `get_id()` (Spike 03b)

### C · Normalization
- **A pure function** → golden file tests (input: Start + Stop snapshots JSON → the expected net result)
- Windows opened and closed during the recording and processes without windows are invisible by the nature of the model
- The K10 filter, the Start/Stop difference and reference consistency (`transient_for`, pid) are checked
- Opening order = `stable_sequence` order

### D · Resolution
**Layer 0 — deterministic (always)**
- The restore path is determined from the **AppID + `.desktop`**, not from the path the application was launched by in the recording
- `.desktop` discovery (Flatpak export directories included)
- `.desktop` and MIME resolution are done **with the session environment** (`XDG_CURRENT_DESKTOP=GNOME`). Without this variable `gnome-mimeapps.list` is skipped and the wrong default is chosen (Spike 2, S5)
- `DBusActivatable=true` → `org.freedesktop.Application.Open/Activate`
- `Exec=` field codes `%u %U %f %F` → "open with this URI/file"
- Nautilus: `OpenWindowsWithLocations` → `ShowFolders`
- Terminal: cwd + (approved) foreground command → xdg-terminal-exec or a user template

**Layer 1 — LLM (only the unresolved ones)**

```mermaid
flowchart TD
  S["Unresolved window"] --> M{"Is there a man page?"}
  M -- no --> X["Open without in-application state"]
  M -- yes --> Q06["Qwen3-0.6B"]
  Q06 --> V1{"Validator"}
  V1 -- passed --> OK["Rule → approval → store"]
  V1 -- failed --> Q17["Qwen3-1.7B"]
  Q17 --> V2{"Validator"}
  V2 -- passed --> OK
  V2 -- failed --> X
```

- Input: `LANG=C`, a plain-text man page with a fixed width, filtered by keywords
- Output: JSON Schema → llama.cpp grammar (syntax guaranteed; **meaning not guaranteed**)
- Validator: schema · does every flag appear in the man text · are the arguments only from the recording · is it the same binary as `Exec=`
- Temperature 0, a fixed seed, a pinned model + llama.cpp version, thinking mode off
- Rule cache key = **application identity + package version** (invalidated on update)

### E · Plan + confirmation
- A declarative, versioned plan file + a readable summary + a diff
- Nothing becomes permanent without confirmation
- Every approved / corrected plan → added to the **evaluation set**

---

## 💻 Terminal restore rule

```mermaid
flowchart TD
  T["Terminal window"] --> FG{"Is there a foreground command?"}
  FG -- no --> CWD["Open with the cwd only"]
  FG -- yes --> SUDO{"Does it contain sudo?"}
  SUDO -- yes --> NO["Never run automatically<br/>(cwd only)"]
  SUDO -- no --> KNOWN{"Is it a known entry command?<br/>toolbox enter · podman exec -it<br/>ssh · picocom/minicom · tmux attach"}
  KNOWN -- yes --> PRE["Pre-checked suggestion<br/>on the confirmation screen"]
  KNOWN -- no --> SUG["Unchecked suggestion<br/>(make deploy, git push… never by itself)"]
```

The point where the chain breaks = **the foreground command of the terminal pty**. The cwd inside containers/SSH is out of scope.

Note (Spike 2): a GUI application launched from a terminal stays in the shell's scope, in the same place as the shell's other children (`grep`, `sed` …). If it has a window, it is recorded with its own AppID per K10 and restored through its `.desktop`, independently of the terminal.

---

## 🛡️ Pre-check (preflight): a single report, continue / cancel

The whole plan is checked before any application is started.

| Check | If "Continue" is chosen |
|---|---|
| Monitor set (connector + vendor/product/serial; from the EDID, decoded by mutter) | Windows on a missing monitor → the primary monitor. **Never move to a monitor that does not exist** (risk of a Shell crash) |
| Resolution / scale difference | Positions are scaled proportionally |
| No application / `.desktop` | The window is skipped |
| No cwd | The home directory |
| Serial device not plugged in | The terminal opens, the command does not run |
| No toolbox container | The terminal opens on the host |

---

## 📦 Scope v1

| ✅ In | ❌ Out (for now) |
|---|---|
| Window layout (position, size, monitor, workspace, state, order) | The cwd inside containers / SSH |
| Restarting applications | tmux internal state |
| Terminal cwd | **Exact** matching for one process / several windows (a guess by order + a warning on the plan screen) |
| Foreground command: suggestion + explicit confirmation | Input recording / replay |
| Nautilus location | Video recording |
| Applications that can be opened with `%U` / `%F` | Layer 1 for applications without a man page |
| Pre-check + continue/cancel | Windowless background processes |
| Layer 1 (those with a man page) | Live monitoring / event stream (K8, v2) |

---

## 🧠 Model decision

| | Choice | Reason |
|---|---|---|
| Default | **Qwen3-0.6B** (Q4_K_M, ~462 MiB) | The smallest, Apache-2.0, CPU is enough |
| Fallback tier | **Qwen3-1.7B** (Q4_K_M, ~1.28 GB) | More reliable |
| Quantization lower bound | **Q3_K_M** | Q2_K breaks small models |
| Runtime | **llama.cpp `llama-server`** (child process) | Not RamaLama (container download) |
| Distribution | Weights not in the repository; **download with approval** on first enabling | The model license is passed on to the user |
| Fine-tuning | **None for now** | RAG/context > fine-tuning (for knowledge). Re-evaluated as the eval set grows |

---

## 🚫 Considered and rejected

| Approach | Reason |
|---|---|
| Application-specific adapter code | Short-lived, fragile |
| Keyboard/mouse recording + replay (AutoIt style) | Not deterministic, repeated side effects, keylogger risk, hard on Wayland |
| Screen video → LLM | Losing exact information into pixels and making it guess; 1 FPS sampling; privacy |
| The LLM generating input injection | All the problems of replay |
| Running `--help` | Risk of side effects → replaced with **man** |
| RamaLama | Container image = a big download |
| FunctionGemma 270M | Fine-tuning required, Gemma terms |
| LFM2.5 | Source-available license (revenue threshold) |
| Waiting for GNOME's built-in session restore feature | Needs application participation; the release is uncertain |
| Making the "opened by hand" distinction from the systemd unit name / the process | On the D-Bus path the user, search and another application cannot be told apart; autostart also gets `app-gnome-*.scope` (Spike 2) → K10 |
| Reading window data from outside with `org.gnome.Shell.Introspect` | `GetWindows` → `AccessDenied` (only the portal allowlist or unsafe mode) (Spike 2) |
| Event-stream-based recording (for v1) | Per Principle 1, most events are thrown away in the end; two snapshots are enough (Spikes 03b, 04) → K12. Deferred to v2 for live monitoring (K8) |

---

## 📝 Decision log

| # | Decision |
|---|---|
| K1 | Architecture: a thin GJS extension + a Go daemon, over D-Bus. The extension is required: the Introspect API cannot be used from outside (Spike 2) |
| K2 | Recording method: structured data (not video/input) |
| K3 | LLM local, CPU, Qwen3-0.6B → 1.7B |
| K4 | Containers/SSH: restore until the process chain breaks |
| K5 | One process / several windows matching: not supported |
| K6 | Monitor change and errors: a pre-check report + continue/cancel |
| K7 | Layer 1 knowledge source: `man` only |
| K8 | ~~Proc connector as the primary source + polling fallback~~ → **withdrawn from v1, deferred to v2 (live monitoring)** (K12). The Spike 1 findings are in B · Recording → Deferred |
| K9 | Development/test: Proxmox VM |
| K10 | The "opened by hand" criterion is **window-based**: an AppID with a NORMAL window without `transient_for` when the recording stops. The process side only gives the window's context (Spike 2; consistent with Principle 1) |
| K11 | Extension development loop: **nested headless shell** (`dbus-run-session gnome-shell --wayland --no-x11 --headless --virtual-monitor …`), `GSETTINGS_BACKEND=memory` + `XDG_DATA_HOME` for isolation; the agent runs it entirely over SSH (~7 s per round). Visual check: `--devkit`. The real session only for the final verification (Spike 03a). Limit (Spike 03b): on this VM mouse input does not reach devkit, and the nested shell with X11 enabled hangs (`--no-x11` required). ⚠️ With a shared `XDG_RUNTIME_DIR`, the nested session stops the main session's `xdg-document-portal` (Spike 04; reproduced in the extension repository's first test run). **Fix:** the nested session uses a separate `XDG_RUNTIME_DIR` (`~/preppy-nested/runtime`, 0700); the script checks as a prerequisite that the main session's portal is `active`, does not restart the portal itself, detaches the FUSE mounts at the end and verifies that nothing is left over (`preppy-shell-extension/tools/nested-test.sh`). Verified only on the VM, in 2 runs → more runs are needed before running it on the desktop used every day |
| K12 | **Recording model: two snapshots.** Start: window ids + gnome-shell `(pid, starttime)`. Stop: a full read, the K10 filter, the difference, the opening order with `stable_sequence`. No event subscription; K8 deferred (Spikes 03b, 04) |

---

## 🔴 Risks (current)

| Risk | Status |
|---|---|
| Context inside containers/SSH | **Out of scope** (K4) |
| Matching a process with several windows | **Out of scope** (K5). Applications activated through D-Bus (`--gapplication-service`, e.g. Text Editor, Nautilus) run in a single process; it will come up with frequently used applications. No problem on the recording side: windows on the same pid are told apart with `get_id()` (Spike 03b). The problem is on restore: opening N windows in the same process depends on the application |
| Monitor identity / topology | Handled by the **pre-check** (K6). Reading it from the API is **verified** (Spike 03b): connector + vendor + product + serial; the raw EDID from DisplayConfig/sysfs. ⚠️ On real monitors the serial may be empty, or the same for two monitors of the same model → the identity must be evaluated together with the connector (to be verified on a physical machine) |
| Monitor/EDID behaviour cannot be proven on the VM | The VM displays are virtual (virtio-gpu, SPICE). Only the API level can be verified on the VM; real monitor behaviour must be verified **on a physical machine** |
| An extension update requires logging out and back in | Accepted (Spike 03a). The daemon must support the old protocol version (A · Infrastructure) |
| Side effects of running commands | Solved with **man** (K7). Foreground commands are subject to confirmation |
| The shell restarting during the recording | The window ids become invalid (Spike 04) → detected with gnome-shell's `(pid, starttime)` from Start, the recording counts as invalid (A · Infrastructure) |
| A window hidden and shown again counts as "new" | Accepted (K12 limitation). It shows up on the E · confirmation screen, and the user can remove it. From the source; not verified |
| The nested test session affecting the main session | Observed: with a shared `XDG_RUNTIME_DIR`, `xdg-document-portal` stopped (Spike 04, the extension repository's first run). Prevented with a separate `XDG_RUNTIME_DIR` (2 runs, VM) + a prerequisite and leftover check in the script (K11). Few runs → keep monitoring |
| Proc connector permission / system-wide events (privacy) | **Not applicable in v1** (K12): the daemon reads `/proc` only for the pids of the recorded windows. If the event model (v2) comes: the unprivileged subscription is verified (Spike 1), a user filter is required |
| Applications that manage their own geometry (Firefox, Electron) override the position | Open. Delayed reapplication; no complete fix |
| Conflict with GNOME's built-in session restore | Open. To be handled when the feature arrives |
| Extension maintenance (a GNOME release every 6 months) | Accepted. The extension surface is minimal (no event subscription, K12) |

---

## 🧪 To verify on the VM

**Completed spikes** (details: `preppy-spikes/spikes/<spike>/RESULT.md`)
- [x] **Spike 1** (`01-proc-connector`): the unprivileged CN_IDX_PROC subscription works (kernel 7.3.8). Not used in v1 (K12)
- [x] **Spike 2** (`02-launch-paths`): launch paths, unit forms, `systemd-cgls --user` → the distinction is made from the window (K10); the Introspect API is closed from outside
- [x] **Spike 03a** (`03a-ext-loop`): extension development loop → nested headless shell (K11); `--devkit` works; `mutter-devkit-51.2` is needed (for the viewer), `mutter-devel` is not needed
- [x] **Spike 03b** (`03b-windows`): the whole B · Recording list can be read from the extension (except the raw EDID; available from DisplayConfig/sysfs); applications open in the nested shell; `--virtual-monitor` can be given more than once
- [x] **Spike 04** (`04-snapshot-model`): `stable_sequence` is a single monotonic counter, `get_id()` is not reused, the Start/Stop difference is correct → K12

**Open items**
- [ ] Hide/show (real unmap/remap) → a new id and seq (K12 limitation; seen in the source)
- [ ] Shell restart in the main session: id/seq behaviour and `(pid, starttime)` detection
- [x] A separate `XDG_RUNTIME_DIR` for the nested session → prevents the portal conflict (VM, 2 runs; `preppy-shell-extension/tools/nested-test.sh`)
- [ ] The fullscreen state and the monitor read after moving between monitors
- [ ] Is `XDG_CURRENT_DESKTOP` in the environment of the `systemd --user` service (for MIME resolution)
- [ ] Does `OpenWindowsWithLocations` still exist in Nautilus 51 (`gdbus introspect`)
- [ ] The traces left when Nautilus "Open With" opens an application that is not DBusActivatable
- [ ] Clicking a running D-Bus application again in the grid (does it leave a trace)
- [ ] The unit name of Flatpak applications (`app-flatpak-…`) and `sandboxed_app_id`
- [ ] Can the man pages of Flatpak applications be read from the host
- [ ] Which namespace `/proc/<pid>/cwd` refers to for Flatpak processes
- [ ] The cwd seen from the host after `toolbox enter`
- [ ] Fedora 45 packages: `llama-cpp`, `xdg-terminal-exec`
- [ ] Monitor scenarios with multiple displays (SPICE) on Proxmox (several `--virtual-monitor` in the nested shell as an alternative)
- [ ] How to turn off Qwen3's thinking mode (model card)
- [ ] **On a physical machine:** are EDID, serial and `display-name` filled on real monitors; two monitors of the same model

**If the event model (v2) comes** (not needed in v1, K12)
- [ ] Proc connector: the `proc_input.event_type` filter; subscribing as a `systemd --user` service; the `/proc` `hidepid` state
- [ ] `startup_id` for an Xwayland application opened from the grid; WindowTracker `startup-sequence-changed`

## 🧪 Test pyramid

1. **Unit:** golden file tests of stage C (Start + Stop snapshots JSON → the expected net result)
2. **Integration:** open applications with a script → verify the snapshot (a clean start from a Proxmox snapshot). For the extension, the nested headless shell (K11). The isolation is partial: dconf is separated with `GSETTINGS_BACKEND=memory`, `XDG_RUNTIME_DIR` with a separate directory; `~/.cache` and the system bus are shared (a GDM registration attempt was observed) → the snapshot principle holds
3. **Evaluation:** an eval set from real cases for Layer 1 (Layer 0 coverage rate + model accuracy + CPU time)

---

## ❓ Open questions

- [ ] **Tabs:** a terminal with several tabs → is each tab a separate window, or tabs in a single window? (The latter needs a terminal-specific flag)
- [ ] The pre-check screen for automatic restore at login: a modal in the extension, or a notification with action buttons?
- [ ] **Windows already open when the recording starts** (Start ∩ Stop): they can be separated mechanically (K12); whether to include them in the recording is a policy decision. The suggested default is "ask the user"
- [x] ~~Is the "opened by hand" distinction made from the process or from the window?~~ → **From the window** (K10, Spike 2)
- [x] ~~Recording model: event stream or two snapshots?~~ → **Two snapshots** (K12, Spike 04)
