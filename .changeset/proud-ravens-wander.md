---
type: feat
scope: shiprig
"github.com/rigsmith/rigsmith"
---

shiprig reads its config from the `SHIPRIG_CONFIG` environment variable, in the unified `shiprig.jsonc` shape, for CI wrappers such as the shiprig GitHub Action: its `changeset` key is the changeset config and its other top-level keys the release config, each one more source that conflicts with a file of its own kind. `SHIPRIG_CONFIG_DEFAULT` fills in only where nothing else configures shiprig, so `SHIPRIG_CONFIG_DEFAULT='{}'` lets `shiprig status` plan on the defaults in a repo that was never set up. `shiprig config path` prints the variable's name when it is the source, and the new `config path --json` reports where the changeset and release configs each resolve from.
