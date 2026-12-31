# Updating garminctl

This page is about garminctl itself, the program on your computer. For watch
software and watch apps, use the **Updates** tab or
[`garminctl updates`](cli.md#settings-and-apps).

garminctl never replaces itself without being asked, and it looks for a newer
version only when you run `garminctl self-update`. Your system's own updates do
not include it either: the DEB and RPM packages add no package repository.

| You installed | Update |
| --- | --- |
| Windows Setup, Ubuntu DEB or Fedora RPM | [Install the newer package](#install-a-newer-package). |
| The Linux archive, also in WSL | [`garminctl self-update`](#update-the-linux-cli). |
| The Windows archive | Stop garminctl, then replace `garminctl.exe` with the one from the newer archive. |
| The CLI, with Go | [Install the newer version with Go](#update-a-cli-installed-with-go). |

A server or an MCP client that is running keeps its old version until you restart
it. MCP configuration can stay unchanged when its URL or executable path stays the
same. Your [data](desktop.md#where-garminctl-keeps-its-data) stays in place.

## Install a newer package

1. Download the newer package for the same system and architecture from
   [GitHub Releases](https://github.com/DevWolk/garminctl/releases/latest).
   In the desktop app, **Help → Application updates…** opens the
   **Application** tab, which shows the installed version and links there.
2. Quit garminctl. Stop any separate `garminctl serve` process too.
3. Install the package:

   | Installation | Command |
   | --- | --- |
   | Windows | Run the new Setup and keep the existing installation directory. |
   | Ubuntu DEB | `sudo apt install ./garminctl_NEW_VERSION_linux_amd64.deb` |
   | Fedora RPM | `sudo dnf upgrade ./garminctl_NEW_VERSION_linux_amd64.rpm` |

   Replace `NEW_VERSION` with the downloaded version.
4. Open garminctl again.

Windows Setup also updates the server copy made by `garminctl autostart on`. A
copy in use by a running server keeps its old version.

## Update the Linux CLI

```sh
garminctl self-update
```

This downloads the newest release for your system from GitHub, checks its
signature with the key built into the program and replaces the program. When you
already have the newest version, it says so and downloads nothing.

- Nothing is replaced when the download is incomplete or the signature is wrong.
- The old program stays beside the new one as `garminctl.previous`. To go back,
  run `mv garminctl.previous garminctl` in that folder.
- You need the right to write to the folder of the program.
- Prereleases are not offered.
- Only the program from the Linux archive does this. The one of a DEB or RPM
  package refuses: the archive has no native USB access. So does a source build.

## Update a CLI installed with Go

Replace `vX.Y.Z` with a published version:

```sh
garminctl_version=vX.Y.Z
CGO_ENABLED=0 go install \
    -ldflags "-X main.version=$garminctl_version" \
    "github.com/DevWolk/garminctl/cmd/garminctl@$garminctl_version"
```

`go install` writes to `GOBIN`, which may not be the first `garminctl` on your
`PATH`; see the [Go command reference](https://go.dev/ref/mod#go-install). Without
the version flag the CLI displays `dev`. A source build has no desktop app.

Sources: [`self-update`](../internal/containers/application).
