---
type: fix
scope: shiprig
"github.com/rigsmith/rigsmith"
---

shiprig pushes .NET packages to nuget.org by URL when no `dotnet.packageSource` is set. It used to push with `dotnet nuget push --source nuget`, a source name that a GitHub runner doesn't have (setup-dotnet registers nuget.org as `nuget.org`), so the push failed with "source 'nuget' is invalid". The default is now `https://api.nuget.org/v3/index.json`; a configured `packageSource`, URL or NuGet.config name, is pushed to as before. A `publish --dry-run` now prints the exact `dotnet nuget push` command it would run, source included, so a source that won't resolve shows before a real release. It still packs and pushes nothing.
