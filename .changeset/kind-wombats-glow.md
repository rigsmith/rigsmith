---
type: fix
scope: rig
"github.com/rigsmith/rigsmith"
---

`rig stack` commands start fewer git processes: the stackspace's root and its `rig.stackHome*` and `remote.origin.url` settings are found once and remembered for the rest of the command, rather than asked of git each time a step needs them. A remembered answer is used only while the repository's `.git` and config file on disk are unchanged, so a setting rig or anything else writes in the meantime is read again.
