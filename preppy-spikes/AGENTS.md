# preppy-spikes 
Disposable exploratory experiments for preppy. It's not a product code. Design: docs/whiteboard.md 

## Test VM 
- Command: `ssh preppy-vm '<command>'` (Fedora 45, GNOME 51, Wayland; GNOME logged in, user bus accessible via SSH) 
- Go: `CGO_ENABLED=0 go build` in microVM, copy under `preppy-vm:~/spikes/` with `scp` 

## Rules 
- Do not use sudo, install packages or change system settings on the VM; if necessary, stop and ask.
- Before attempting an experiment that will change the VM state, stop and ask for a snapshot. 
- Each experiment under `spikes/NN-ad/`; `RESULT.md`: question, commands run, raw output, result, source. 
- Mark what cannot be verified as "unverified"; Don't write it as a predicted result. 
- Do not modify docs/whiteboard.md; suggest the effect in RESULT.md.
- `raw/` directories are local only (git-ignored); RESULT.md keeps the excerpts that matter.
- Commit is assigned by the user.
