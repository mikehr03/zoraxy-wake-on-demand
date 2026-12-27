# Third-party notices

What this plugin takes from other projects, whose it is and under which license. The full texts are in
[`licenses/`](licenses/). Nothing here changes the license of the plugin itself: [AGPL-3.0](LICENSE).

## In this repository and in the finished plugin files

| Component | License | What is used |
|---|---|---|
| [Zoraxy plugin library](https://github.com/tobychui/zoraxy/tree/main/src/mod/plugins/zoraxy_plugin) by Toby Chui and the Zoraxy contributors | [AGPL-3.0](LICENSE) | `mod/zoraxy_plugin`, included unmodified |

## Only in the finished plugin files

The files in a [release](https://github.com/mikehr03/zoraxy-wake-on-demand/releases) are static Go programs, so they
also contain parts of Go itself. There are no other Go modules (see `go.mod`).

| Component | Version | License |
|---|---|---|
| [Go](https://go.dev) runtime and standard library | 1.24.x, 1.24.13 in release 1.1.0 | [BSD-3-Clause](licenses/Go.txt), [further notices](licenses/Go-further-notices.txt) |
| `golang.org/x/crypto`, `x/net`, `x/sys`, `x/text` | the copies inside Go's standard library | [BSD-3-Clause](licenses/Go.txt), same text as Go |

`go version -m <file>` shows the exact Go version of a finished file.

## Not included

The plugin's page in Zoraxy uses jQuery, Semantic UI and the styles that Zoraxy itself serves. The plugin only links to
them and does not ship them.

## Source of a finished plugin file

The source of each release is in this repository under the tag of the same version. `.github/workflows/release.yml`
shows the exact build commands.
