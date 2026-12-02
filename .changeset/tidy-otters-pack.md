---
type: fix
scope: shiprig
"github.com/rigsmith/rigsmith"
---

.NET projects that set `IsPackable` to false are no longer released. Before, a project that inherited its version from a shared `Directory.Build.props` was listed, versioned, packed and pushed whatever its `IsPackable` said, so a repo's test and sample projects went out beside its libraries. `IsPackable` is read across the project and the `Directory.Build.props` files it inherits, as it already was for projects with no version in the tree, and a test project that references `Microsoft.NET.Test.Sdk` without setting `IsPackable` is left out too, as `dotnet pack` would leave it. `dotnet.user` now takes `env:NAME` the way `dotnet.auth` does, so a workflow can pass the nuget.org account name from a secret; an OIDC publish whose variable is unset or empty fails with an error naming it. When `dotnet.user` isn't set, NuGet trusted publishing reads the account from the `NUGET_USER` environment variable, so a GitHub workflow publishing to nuget.org needs only `id-token: write` and `NUGET_USER` from a secret: no `dotnet.auth`, no NuGet login step, and no config. With neither set, the error names both. The shiprig docs and the rigsmith-tools skill now walk through NuGet.org trusted publishing, including the policy naming the repository and workflow file, and checking with `publish-plan` or a dry run first.
