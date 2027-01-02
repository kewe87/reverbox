# Building Reverbox yourself

Most installs don't need any of this: `tools/install.py` and Home Assistant's update card use the signed
releases. This page is for changing the daemon, the kernel or the root filesystem.

## 1. Set up your computer

Everything is Go, Python 3 and bash. The kernel and bluez-alsa build on Linux.

**Linux** (Ubuntu 24.04 or Debian; other distributions have the same packages under similar names):

```
sudo apt install git python3 build-essential bc bison flex libssl-dev curl xz-utils bzip2 pkgconf
```

and Go 1.27.5 or later from [go.dev/dl](https://go.dev/dl/) (distribution packages are often older).

**Windows:** install [Git for Windows](https://git-scm.com/download/win) (Git Bash runs the `.sh`
scripts), [Go](https://go.dev/dl/) and [Python 3](https://www.python.org/downloads/). For the kernel
and bluez-alsa, install WSL with Ubuntu (`wsl --install -d Ubuntu`) and the Linux packages above inside
it. On Windows, type `python` where this page says `python3`.

**macOS:** `xcode-select --install` (git, bash, Python 3), then `brew install go`. Everything but the
kernel and bluez-alsa builds on macOS; for those two, use a Linux machine or virtual machine, or the
release's kernel and root filesystem.

Get the code. Everything is in this repository; the voice software (the daemon) is in `echod/`, which began as
[TECHO5](https://github.com/HuskerMinion/techo5)'s:

```
git clone https://github.com/kewe87/reverbox
cd reverbox
```

## 2. Fetch the inputs

```
python3 tools/fetch-inputs.py --device dot --dot . --out inputs
```

That fills `inputs/` (git-ignored) with Alpine's base image, `busybox.static`, the wake word models, and
the packages in [tools/linux/packages-rescue.txt](../tools/linux/packages-rescue.txt) (`apks-dot/`: the
rescue environment's Wi-Fi, SSH and firewall), [tools/linux/packages-bt.txt](../tools/linux/packages-bt.txt)
(`apks-bt-dot/`: BlueZ, bluez-alsa's libraries and codecs),
[tools/linux/packages-rootfs.txt](../tools/linux/packages-rootfs.txt) (`apks-rootfs-dot/`: what only the
running system needs, which the boot image is too small to carry) and
[tools/linux/packages-hotspot.txt](../tools/linux/packages-hotspot.txt) (`apks-hotspot-dot/`: the sign-in
hotspot's dnsmasq).

The base image is pinned, so the list of the root filesystem also names the base's own packages that Alpine has
newer builds of; they are unpacked over it. [tools/linux/packages.sha256](../tools/linux/packages.sha256) holds the
sha256 of every package and of `busybox.static`, and `build-rootfs.py` takes no other file. When a package changes,
change its list, its sum and the list of versions in [NOTICE](../NOTICE), which `build-rootfs.py` checks: the image
has no package database.

No firmware is an input: each unit adopts its own from its Fire OS system partition into the slot store
on first boot (`tools/linux/rootfs/etc/techo5/boot.sh`).

## 3. The daemon and tools

In bash (Linux, macOS, or Git Bash on Windows):

```
export GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0
L=github.com/HuskerMinion/techo5/echod/internal/layout
(cd echod && go build -tags dot,reverbox -trimpath -ldflags "-s -w -X '$L.Product=Reverbox'" \
  -o ../bin/reverbox-echod-arm ./cmd/echod)
go build -o bin/wmtup ./cmd/wmtup
unset GOOS GOARCH GOARM CGO_ENABLED
```

`layout.Product` is the name the daemon gives itself; without it, it says TECHO5.

The root filesystem carries no `btbridge` of its own: echod is it too (`echod/cmd/internal/multicall`),
and `build-rootfs.py` makes `/usr/local/bin/btbridge` a hard link to `/usr/local/bin/echod`, stopping when the
daemon does not carry it. It also leaves out what the packages bring that nothing on the unit uses
(`DROP_UNUSED`: `eapol_test`, `btmon`, the GObject introspection files and a few libraries no program loads),
makes `/bin/busybox` a hard link to the static busybox, and reads the tarball back to check that every library a
program needs is in it (`tools/linux/elfdeps.py`).

AirPlay 2 comes from `tools/linux/build-shairport-sync.sh` (Linux or WSL, with zig; its first lines name the
packages it needs), which writes `bin/techo5-shairport-sync-arm` and `bin/techo5-nqptp-arm`. Copy them to
`bin/techo5-shairport-sync` and `bin/techo5-nqptp`; without them the image has the classic AirPlay receiver only,
and `tools/release.ps1` refuses to publish it.

The classic AirPlay receiver and `wpa_supplicant` are built in an Alpine armv7 root under QEMU, so on
Linux (or WSL) with `qemu-user-binfmt`, user namespaces (`unshare --map-auto`) and Alpine's `apk.static` as
`~/apk/apk.static` (or `APK=`):

```
bash tools/linux/build-shairport-classic.sh    # -> build/shairport-classic/shairport-sync
bash tools/linux/build-wpa-supplicant.sh       # -> build/wpa_supplicant-radar/wpa_supplicant, wpa_cli, wpa_passphrase
```

Both take the base image from `inputs/` (`REVERBOX_INPUTS`).

## 4. The kernel (Linux)

Reverbox has two kernels, both based on LibreEcho's ([hardware.md](hardware.md#linux-618-and-61)): Linux 6.1, which
Rescue Mode runs, and [Linux 6.18](#linux-618), which a new install runs, built with the same script. They need the Arm GNU
Toolchain (`arm-none-linux-gnueabihf`) on PATH. Linux 6.1:

```
bash tools/linux/build-kernel-61.sh       # -> build/kernel-61/reverbox-kernel-61.zImage-dtb
bash tools/linux/build-kernel-61.sh --source-only --source-tarball build/kernel-61/reverbox-kernel-61-source.tar.xz  # its source, which release.ps1 ships beside it
```

[Rescue Mode](rescue.md) runs on the same kernel; there is none to build for it.

To build from a tree of our own kernel fork instead, give a repository (URL or local clone) and a full
commit id, `--source REPO --commit ID`, or set `KERNEL_SOURCE` and `KERNEL_COMMIT`. That commit is built as
it is, with its own `arch/arm/configs/reverbox_radar.config`.

The script names the builder `kewe87@reverbox` in the kernel, with a fixed build number and the date of the
commit that is built, so the same source gives the same image; `KBUILD_BUILD_USER`, `KBUILD_BUILD_HOST`,
`KBUILD_BUILD_VERSION` and `KBUILD_BUILD_TIMESTAMP` override them.

`--source-tarball FILE` writes the kernel's complete corresponding source, for a release to carry beside the
binary; `--tree DIR`, run from the tarball's own `reverbox/` copy of the script, builds it again (the README in
the tarball has the command).

### Linux 6.18

```
bash tools/linux/build-kernel-61.sh --linux-618           # -> build/kernel-618/reverbox-kernel-618.zImage-dtb
bash tools/linux/build-kernel-61.sh --linux-618 --probe   # -> build/kernel-618-probe/reverbox-kernel-618-probe.zImage-dtb
```

6.18.71 from LibreEcho's pinned commit, with the changes in `tools/linux/kernel-618-patches/` and the settings in
`tools/linux/kernel-618-radar.fragment`. Releases ship it for the unit's boot image, which `tools/update-boot.py`
writes; the rescue system runs the 6.1 kernel. It has no access point: the daemon opens its sign-in hotspot on
3.18 and 6.1 only.

The probe is the build for a first start on one unit with the rescue system in boot_b:

```
python3 tools/update-boot.py --serial <serial> --address <address> --probe-618 \
    --kernel build/kernel-618-probe/reverbox-kernel-618-probe.zImage-dtb
python3 tools/linux/kernel-618-probe/collect.py --address <address>   # once it runs again, or from Rescue Mode
python3 tools/update-boot.py --serial <serial> --address <address>    # back to the release's 6.1
```

Its image starts with `tools/linux/kernel-618-probe/init`, which feeds the watchdog (the probe kernel stops
feeding it by itself after 120 s) and writes the kernel log to `/data/techo5-linux/probe-log/`, the last 8
starts. `linux.img` stays the 6.1 image and the probe stays on trial, so the rescue system puts 6.1 back when a
later start fails twice. The log begins once the slot has checked and mounted userdata, or 30 s after the
partition appeared.

## 5. bluez-alsa (Linux)

Nothing to build: bluez-alsa comes as Alpine's package (`tools/linux/packages-bt.txt`).

Skipping step 4? Take the release's kernel (the installer's default).

## 6. The root filesystem

```
python3 tools/linux/build-rootfs.py --daemon bin/reverbox-echod-arm --release v0.0.0-test --out build/rootfs.tar.gz
```

[mkrootfs.py](../tools/linux/mkrootfs.py) unpacks the Alpine base and the packages, adds the binaries
and [tools/linux/rootfs](../tools/linux/rootfs), and writes the tarball with root ownership. It needs no
root, QEMU or Linux.

AirPlay 2 is in the image only if `bin/` has its programs, `bin/techo5-shairport-sync` and `bin/techo5-nqptp`.
Without them the script says so and builds the image without it.

## 7. Install your build

On a unit in TWRP or rooted Fire OS, the installer takes your files in place of the release's:

```
python3 tools/install.py --serial <serial> --rootfs build/rootfs.tar.gz --kernel build/kernel-61/reverbox-kernel-61.zImage-dtb --dry-run
python3 tools/install.py --serial <serial> --rootfs build/rootfs.tar.gz --kernel build/kernel-61/reverbox-kernel-61.zImage-dtb
```

On a unit already running Reverbox (SSH switched on in Home Assistant, with a key):

- a new kernel: `python3 tools/update-boot.py --serial <serial> --address <address> --kernel build/kernel-61/reverbox-kernel-61.zImage-dtb`;
- a new daemon, until the next reboot:
  `scp bin/reverbox-echod-arm root@<address>:/run/echod-test` then
  `ssh root@<address> 'mount --bind /run/echod-test /usr/local/bin/echod && killall echod'`. It goes in
  `/run`, root's alone and not capped, rather than `/tmp`, which is bounded at 32 MB, less than a daemon,
  and which anyone on the device can write to.

## Your own builds from a custom update server

A daemon built with a custom update server asks that server for updates before this repository's
releases (`echod/internal/update/custom.go`): a fleet controller, for example, that hands your
units builds of your own. Its public key and address are stamped in at build time, and the server's
manifest is believed only with that key's signature, as a release's is with the release key's:

```
export GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0
U=github.com/HuskerMinion/techo5/echod/internal/update
L=github.com/HuskerMinion/techo5/echod/internal/layout
(cd echod && go build -tags dot,reverbox -trimpath \
  -ldflags "-s -w -X '$U.customKey=<base64 ed25519 public key>' -X '$U.customURL=http://<server>:<port>' \
    -X '$L.Product=Reverbox' -X '$L.Version=v2026.12.1.1-custom.1'" \
  -o ../bin/reverbox-echod-arm ./cmd/echod)
unset GOOS GOARCH GOARM CGO_ENABLED
```

Stamp the version, and stamp the same one as the manifest's `version` and in `--release` below. A
daemon built without it reports `v0.0.0-dev`, so the server's build always looks newer than the one
running: with automatic updates on, the unit installs the whole root filesystem again and reboots every
night.

A unit installs a whole root filesystem rather than a daemon, so put yours in the release's own one instead of
building the image:

```
python3 tools/repack-rootfs.py --base reverbox-rootfs-v2026.12.1.tar.gz --echod bin/reverbox-echod-arm \
  --release "reverbox v2026.12.1.1-custom.1" --out build/reverbox-rootfs-v2026.12.1.1-custom.1.tar.gz
```

Check the base against the release's signed `manifest.json` first. Everything but the daemon and
`/etc/techo5-release` stays as the release has it, and the hard links to the daemon run yours. The tool
refuses a base with a member name that has `..` in it or starts with `/`, and a daemon built for another
machine than the base's busybox.

The server serves `<customURL>/fetch/firmware/<arch>/manifest.json` and its `.sig`: base64 of the
ed25519 signature over `TECHO5 custom manifest v1` and a newline, then the manifest's bytes. The
manifest has the shape of a release's (`version`, `binaries`, `rootfs`, keyed by the unit's
architecture, `arm-dot`). Give the version the next number up in the fourth place with a prerelease of your
own (`v2026.12.1.1-custom.1` on top of v2026.12.1), so it ranks above the release it was built on; it is the
version the daemon has stamped in. An unreachable server, or a manifest that is unsigned, signed by
another key or expired, fails the check, so a release does not replace your build while the server is
down. A 404 hands the check to the releases, though: if a newer release is out then, the unit installs
it, and a release's daemon has no custom server, so the unit stays on the releases until you install
your build again. Let the server answer 404 only for units that should go back to the releases.

Stamp an `expires` into the manifest (RFC 3339, e.g. `"expires": "2027-06-30T00:00:00Z"`, as
`mkmanifest -expires` does for a release's) and sign it again before then. Over plain http another
device on the network can replay an old signed manifest and so hold the unit's updates back; an expired
one is no longer believed.

Install the first such build the usual way ([7](#7-install-your-build)); after that the unit takes the
server's builds as updates.

## Package versions

The package lists name exact Alpine versions. Alpine keeps only the newest build of each package, so an
old version eventually disappears from its mirror; `fetch-inputs.py` then takes the newest and says so.
`build-rootfs.py` then stops with `does not match packages-rescue.txt`: bring the list's pin up to the
version that was fetched, and build again. Releases don't depend on this: the rescue packages are published
with each release, and the lists are brought up to date (and tested) before a release.

## Releases (maintainer)

```
pwsh ./tools/release.ps1 -Version v2026.12.1 -Notes "..." -DryRun
```

A PowerShell script for the maintainer's Windows machine. The version is the year, the month and a count within
that month: `v2026.12.1`, then `v2026.12.2` for the second release of the same month; it is also the tag. The
TECHO5 version the daemon is made from is given with `-Techo5Base` and named in `CHANGELOG.md`. A version whose
`CHANGELOG.md` heading says `(Beta)` has that in its title too.

It builds the daemon from `echod/`, `wmtup` and the root filesystem, and publishes them with the Linux 6.1 kernel,
the kernel's source, the rescue packages and the Rescue Mode program `reverbox-rescue-arm`, which it also builds
from `echod/`. The daemon has to take its updates from this repository, which the script checks in the built file.
It needs `-KernelRadar61` and `-KernelRadar61Source` (or what step 4 left in `build/kernel-61/`) and the programs
in `bin/`.

It also packs the program as `Reverbox-<version>.zip` ([tools/program-zip.py](../tools/program-zip.py)): what it needs
while it runs, `LICENSE`, `NOTICE` and a short start guide, taken from the committed files. The same commit and
`SOURCE_DATE_EPOCH` give the same bytes on every computer. The manifest names the ZIP like the other files.

The manifest names every file with its sha256 and size, and is signed with the key in `REVERBOX_SIGN_KEY` (or
`-SignKey`): that signature is the installer's only check on what it downloads. Sign with the key the daemon
trusts (`echod/internal/update/trust.go`); `tools/reverboxlib.py` holds the same public key for the installer.
The manifest is stamped with an expiry (`-ManifestExpires`, 180 days by default): a unit no longer believes it
after that, so a release left that long has to be signed again. `SHA256SUMS` is published too, for checking a
file by hand; nothing signs it, so no installer reads it.

A real release (not `-DryRun`) needs `-ThirdPartySources`, the archive of the sources the licenses want beside
the binaries, made from the inputs of [step 2](#2-fetch-the-inputs) and published as
`reverbox-third-party-sources.tar.gz`:

```
python3 tools/linux/reverbox-sources.py --inputs inputs --version v2026.12.1
```

It writes `build/reverbox-third-party-sources.tar.gz` and needs `git`.

## Releases built by GitHub

[build.yml](../.github/workflows/build.yml) builds every file of a release but the signed manifest from public
sources, with `SHA256SUMS` and a build provenance attestation (`gh attestation verify <file> --repo
kewe87/reverbox`). It takes the version from [tools/release.env](../tools/release.env); run it
from the Actions tab to build without releasing. Its last job rehearses the release with a key of its own.

[release.yml](../.github/workflows/release.yml) releases on a tag. Before you push one, `main` needs:

- the version in `tools/release.env`;
- the release texts `docs/releases/<version>.en.md` and `.de.md`;
- a version that is not published yet. A beta says `(Beta)` in its `CHANGELOG.md` heading.

Then tag that commit of `main` with the version and push the tag. The kernels are built afresh, the checks run, and
the last job signs the manifest, checks it against the release key in `tools/reverboxlib.py`, uploads a draft,
compares GitHub's digests, publishes a pre-release, and moves the `dev` release's manifest on. The key is the secret
`REVERBOX_SIGN_KEY` (the content of the key file) in the environment `release`; limit that environment to tags `v*`.

Devices on the *dev* update channel are offered the pre-release. Those on *stable* read GitHub's latest release, which
a pre-release never is. To release it to everyone, run this with a `gh` that may write to the repository:

```
python3 tools/ci-release.py promote --tag v2027.1.4
```

It takes the pre-release mark off and makes the release the latest one, unless a newer version is that already. It
builds nothing and changes no file.

GitHub builds Linux 6.18 with `build-kernel-61.sh`. Linux 6.1 it builds from the source archive published with the
release that has it, pinned by its sha256 in [tools/ci-build.sh](../tools/ci-build.sh), and the result has to be the
released kernel; a new 6.1 kernel is published first and pinned there.

To compare a build with another, or with a release:

```
gh run download <run> -n reverbox-v2026.12.4 -D build/from-github
python3 tools/ci-release.py compare build/from-github v2026.12.4     # or a folder, such as bin/release/v2026.12.4
```

The daemon and the Rescue Mode program come out the same, on Windows and Linux, from the same commit, Go
version and `SOURCE_DATE_EPOCH` (the daemon carries its build date). GitHub takes the time of the commit; set the
same before a local build. The programs built from others' sources can differ between computers.

## Echo Show 5 and 8 (2nd gen)

Their source is in [show/](../show/), a snapshot of one commit of the Shows' source. Do not edit it here: change
the source and take it over again.

```
python3 tools/import-show.py --source <repository with the Shows' source> --commit <commit>
```

[tools/ci-build-show.sh](../tools/ci-build-show.sh) builds everything a release has for them, on Linux (Ubuntu
24.04), from public sources: the two kernels, then the daemon, the root filesystems, the Rescue Mode packages and
the source archive. The Show 5's kernel is a Clang build and needs Clang and LLD 21 (`clang-21 lld-21 llvm-21`, as in
Ubuntu 26.04); the workflow builds that one kernel on Ubuntu 26.04.

```
bash tools/ci-build-show.sh kernel athena
bash tools/ci-build-show.sh kernel cronos618
bash tools/ci-build-show.sh helpers
VERSION=v2027.1.4 TECHO5_BASE=v1.6.91 bash tools/ci-build-show.sh package
```

`helpers` builds the GPU helper with its Mesa and the JPEG decoder (libjpeg-turbo) from `show/`, with Docker and
QEMU's binfmt for armv7, and checks them against the ready-built ones of TECHO5's Show 8 image; `package` stops
without them. The echo canceller and the video decoder are taken ready-built from a TECHO5 release, pinned by its
sha256 in the script.

### Rescue Mode package of a Show

A release has, for each board, `reverbox-show-rescue-<board>.tar.gz`, `.manifest.json` and
`.manifest.json.sig`. On the Show they are named `rescue.tar.gz`, `manifest.json` and `manifest.json.sig` in
`/store/techo5-rescue/` ([show/docs/rescue-show.md](../show/docs/rescue-show.md)). It is installed by hand and
needs the loader in the Show's boot system, which the release's images do not bring yet.

## Where things default

Everything goes into git-ignored folders in this checkout, and each can be moved with an environment
variable: `inputs/` (`REVERBOX_INPUTS`), `build/` (`REVERBOX_WORK`), `backups/` (`REVERBOX_BACKUPS`). The
release script also reads `REVERBOX_KERNEL`. A variable set under its earlier `TECHO5_` name is still read.
