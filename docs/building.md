# Building and releasing ArcMD

Run these commands from the repository root. For a quick start and feature
overview, see the [README](../README.md).

## Package locally

Build a production package for the current platform with the pinned MyGo CLI:

```sh
mygo_version=$(go list -m -f '{{.Version}}' github.com/egoist/mygo)
CGO_ENABLED=0 go run "github.com/egoist/mygo/cmd/mygo@${mygo_version}" build
```

On Apple Silicon Macs, this writes `ArcMD.app` and
`arcmd-0.9.4-arm64.dmg` into `dist/darwin-arm64/`. `mygo.json` configures
Developer ID signing and Apple notarization (`arcmd-notary`); for local
unsigned testing without the Developer ID certificate, pass
`-sign - -skip-notarize`. Add `-platform darwin/universal` for a package
supporting both Apple Silicon and Intel Macs. Package metadata lives in
`mygo.json`; keep its version in sync with `internal/app.Version`.

When bumping the version, also update the version badge URL and its
alt text in both `README.md` (Chinese) and `README.en.md` (English). The README's build badge links
to the workflow configuration; it does not claim a passing CI run. Download cards
link to the releases page until versioned packages are published.

## Arch Linux (x86-64)

With Go and `base-devel` installed, run these commands as a regular user:

```sh
mygo_version=$(go list -m -f '{{.Version}}' github.com/egoist/mygo)
CGO_ENABLED=0 go run "github.com/egoist/mygo/cmd/mygo@${mygo_version}" build -platform linux/amd64
(cd dist/linux-amd64 && makepkg --syncdeps --clean)
```

MyGo generates the `PKGBUILD` and its inputs from `mygo.json`. With the
default `makepkg` configuration, the package is written to
`dist/linux-amd64/arcmd-<version>-1-x86_64.pkg.tar.zst`.

Install the package below, replacing `<version>` with the version in the
generated filename:

```sh
sudo pacman -U 'dist/linux-amd64/arcmd-<version>-1-x86_64.pkg.tar.zst'
```

Launch ArcMD from the desktop menu or with `arcmd`. Upgrade the system
installation with `pacman -U` and the new package.

## Linux AppImage (x86-64 and ARM64)

Build on a Linux host of the target architecture with Go, Bash, curl, GNU
coreutils, tar and `file`. For x86-64, run the following commands. On ARM64,
replace both occurrences of `amd64` with `arm64`.

```sh
go run ./tools/ci build linux/amd64
./tools/ci/appimage.sh linux-amd64 "$(go run ./tools/ci version)"
```

The script takes the portable archive from `dist/release/`, reuses MyGo's
desktop entry, icon, MIME types and resources, and writes
`arcmd-<version>-linux-<arch>.AppImage` alongside it. It checks the version,
architecture and CLI link using `--appimage-extract-and-run` before adding
the AppImage to the target's SHA-256 manifest.

The script verifies pinned releases of [appimagetool](https://github.com/AppImage/appimagetool/releases/tag/1.9.1)
and the [Type 2 runtime](https://github.com/AppImage/type2-runtime/releases/tag/20251108).
To package offline after building the tarball, set `APPIMAGE_TOOLS_DIR` to a
directory containing `appimagetool-<cpu>.AppImage` and `runtime-<cpu>` from
those releases, where `<cpu>` is `x86_64` or `aarch64`.

The desktop app uses the host's GTK 4.14 or newer. PDF rendering uses
`libpoppler-glib` or `pdftoppm`. Run the AppImage directly with FUSE, or
pass `--appimage-extract-and-run` on systems without FUSE.

## GitHub Actions

[CI and packages](../.github/workflows/build.yml) runs on pull requests, pushes to
`main` / `master`, version tags (`v*`), and **Actions → CI and packages → Run
workflow**. It checks formatting, runs `go vet` and the full test suite on
macOS, then builds these packages with `CGO_ENABLED=0`:

| Platform | Architecture | Downloads |
| --- | --- | --- |
| macOS | Intel (`amd64`) | `.dmg` containing `ArcMD.app` |
| macOS | Apple Silicon / M series (`arm64`) | `.dmg` containing `ArcMD.app` |
| Windows | 64-bit (`amd64`) | NSIS installer `.exe` and portable `.zip` |
| Linux | x86-64 (`amd64`) | `.AppImage`, `.deb`, `.tar.gz`, and Arch Linux `.pkg.tar.zst` |
| Linux | ARM64 (`arm64`) | `.AppImage`, `.deb`, and `.tar.gz` |
| Android | ARM64 (`arm64`) | `.apk` |

**Windows 32-bit is currently blocked by the MyGo version pinned in `go.mod`.** Its Windows backend
only implements `amd64` and `arm64`. A `windows/386` build selects an
unsupported backend and fails at startup, even though Go can compile it.
The packaging helper explicitly rejects that target until MyGo implements
it; CI does not publish an unusable 32-bit installer.

Download `packages-<platform>-<architecture>` from the run's **Artifacts**
section (retained for 14 days). Each includes SHA-256 checksums. Tagged release
builds and CI runs with Apple signing secrets produce Developer ID signed and
Apple notarized macOS packages (fork PRs without secrets fall back to ad-hoc
signing without notarization); Windows packages are unsigned. Operating-system
code signing and notarization require separate certificates; they are
independent of the update signing key below.

## Signed updates

In-app signed automatic updates and delta patches target macOS `.app` bundles,
Windows `.exe`/`.zip` installs, and Linux `.tar.gz` portable installs. Linux
`.deb` and Arch `.pkg.tar.zst` packages split files across `/opt/arcmd` and
`/usr/share` under the system package manager layout, so in-app updates are
automatically disabled for them and upgrades are handled by the package manager.
AppImages mount a read-only filesystem. Quit ArcMD, replace the AppImage
at the same path and run `chmod +x` on the new file to keep CLI links working.

`mygo.json` contains the public key used to verify application updates.
Keep the matching private key outside the repository and configure it as
the repository Actions secret `MYGO_UPDATER_PRIVATE_KEY`:

```sh
gh secret set MYGO_UPDATER_PRIVATE_KEY --repo Ciao1019/ArcMD < /secure/path/mygo-update.key
```

The command reads the key through standard input. Never commit the private
key or include it in release assets. Recreating the GitHub repository also
requires configuring this secret again. Local and pull-request builds can
run without it; tagged release builds require it and include signed update
archives and `update-<platform>.json` manifests.

## Publish a release

To publish a release, first set the same version in `mygo.json` and
`internal/app/app.go`, update both README badges, and add a `## X.Y.Z`
section to `CHANGELOG.md`. The changelog supplies the release notes both
on GitHub and in the application's updater. Commit the prepared source,
then push the matching tag:

```sh
git tag v0.9.4
git push origin v0.9.4
```

The workflow rejects mismatched tag/package/app versions. After every
package job succeeds, it verifies the downloads, creates a draft GitHub
Release, uploads the packages and `SHA256SUMS.txt`, then publishes it.
Tags such as `v0.2.0-beta.1` produce prereleases. A retry can finish a draft
but cannot replace an already published release. Only the release job has
write permission, using GitHub's built-in `GITHUB_TOKEN`.

For a validation run without publishing, push a preparation branch and use
**Run workflow** with that branch selected. Manual runs build all six
targets and upload Actions artifacts, including the Arch Linux package in the
`linux-amd64` artifact, but never create a Release. Do not push a version tag
until publication is intended.

## Homebrew tap

[Ciao1019/homebrew-tap](https://github.com/Ciao1019/homebrew-tap) hosts both the
macOS desktop cask (`Casks/arcmd.rb`) and the standalone macOS/Linux CLI formula
(`Formula/arcmd-cli.rb`).

After a stable `vX.Y.Z` tag release succeeds, the `homebrew` job in
[CI and packages](../.github/workflows/build.yml) regenerates and pushes both
files when the repository secret `HOMEBREW_TAP_TOKEN` is configured with a
fine-grained PAT having `Contents: Read and write` access to
`Ciao1019/homebrew-tap`:

```sh
gh secret set HOMEBREW_TAP_TOKEN --repo Ciao1019/ArcMD
```

To regenerate the tap files locally from a release `SHA256SUMS.txt`:

```sh
go run ./tools/ci homebrew 0.9.4 /path/to/SHA256SUMS.txt /path/to/homebrew-tap
```

To reproduce a CI build locally (Go required):

```sh
go run ./tools/ci build darwin/arm64
go run ./tools/ci build linux/amd64
```

The Linux helper generates the `PKGBUILD` and collects the Debian package and
tarball. For an AppImage, run the [AppImage packaging step](#linux-appimage-x86-64-and-arm64).
To produce the Arch `.pkg.tar.zst` locally, run the `makepkg` step in
[Arch Linux (x86-64)](#arch-linux-x86-64). GitHub Actions runs that step in an
Arch Linux container.

Collected downloads are in `dist/release/`. Build macOS DMGs on macOS;
build Windows installers on Windows, where MyGo downloads NSIS if needed,
or install NSIS (`makensis`) on the cross-compilation host. The helper
fails when an expected installer is missing.
