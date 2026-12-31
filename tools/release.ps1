<#
.SYNOPSIS
  Build and publish a Reverbox release (Echo 2nd gen, radar): the signed manifest a unit's updater reads,
  the daemon, and the root filesystem it installs into its spare slot.

.DESCRIPTION
  A unit's daemon follows this repository's releases (TECHO5 echod internal/update/releases_dot.go).

  Built from a TECHO5 checkout of radar-fw (or main, or the commit -Techo5Commit names) with -tags dot:
    reverbox-echod-arm                the daemon (also what a unit takes as a binary update; with
                                      -tags dot,reverbox)
    reverbox-rootfs-<version>.tar.gz  the whole root filesystem for a slot (tools/linux/build-rootfs.py)
    reverbox-kernel-618.zImage-dtb    the Linux 6.18 kernel, based on LibreEcho's
                                      (tools/linux/build-kernel-61.sh --linux-618; GPL-2.0), what
                                      update-boot.py puts on a unit that has Rescue Mode
    reverbox-kernel-618-source.tar.xz its complete source (build-kernel-61.sh --source-tarball)
    reverbox-kernel-618.config        the configuration it was built with
    reverbox-kernel-61.zImage-dtb     the Linux 6.1 kernel: what install.py puts on a unit, the kernel of its
                                      Rescue Mode, and the way back from 6.18 (update-boot.py --linux-61)
    reverbox-kernel-61-source.tar.xz  its complete source
    reverbox-rescue-arm               the program of Rescue Mode (TECHO5 cmd/techo5-rescue, -tags dot);
                                      install.py builds the rescue image from it and the 6.1 kernel
    reverbox-rescue-apks.tar          the packages the rescue initramfs is built from
    Reverbox-<version>.zip            the program people download and double-click (tools/program-zip.py)
    manifest.json                     versions, URLs, sizes and sha256 of those (cmd/mkmanifest)
    manifest.json.sig                 the release key's ed25519 signature over manifest.json

  The release is tagged with its version, vYEAR.MONTH.COUNT, which the manifest carries too.

  -Unsigned builds the files alone, without manifest.json and its signature, and needs no key: the GitHub
  build (.github/workflows/build.yml). With SOURCE_DATE_EPOCH set, the daemon's build date and the times
  in the archives are that one, so the same sources give the same files again.

  Nothing unit-specific is in any of them: no firmware, keys, Wi-Fi or Home Assistant identity, and no
  boot image (those are built per unit by the installer from the unit's own backup).

  A version is the year, the month and a count within that month (v2026.12.2 is the second of December).

.EXAMPLE
  ./tools/release.ps1 -Version v2026.12.1 -Notes "First release." -Techo5 ../techo5 -DryRun
  ./tools/release.ps1 -Version v2026.12.1 -Notes "First release." -ThirdPartySources <archive>
#>
param(
    # vYEAR.MONTH.COUNT, such as v2026.12.1.
    [Parameter(Mandatory)][string]$Version,
    [Parameter(Mandatory)][string]$Notes,
    # A TECHO5 checkout on radar-fw or main, or at -Techo5Commit: $env:TECHO5, else ../techo5 beside this repository.
    [string]$Techo5 = $(if ($env:TECHO5) { $env:TECHO5 } else { Join-Path (Join-Path (Join-Path $PSScriptRoot '..') '..') 'techo5' }),
    # The release signing key (ed25519 seed, base64); only the maintainer has it: $env:REVERBOX_SIGN_KEY. Each
    # REVERBOX_ variable is also read under TECHO5_, its earlier name.
    [string]$SignKey = $(if ($env:REVERBOX_SIGN_KEY) { $env:REVERBOX_SIGN_KEY } else { $env:TECHO5_SIGN_KEY }),
    # How long units believe the signed manifest (mkmanifest -expires; a Go duration). A release older
    # than this stops being offered until it is signed again, so an old manifest served again cannot
    # offer a release since replaced.
    [string]$ManifestExpires = '4320h',
    # The Linux 6.1 kernel (tools/linux/build-kernel-61.sh): $env:REVERBOX_KERNEL, else build/kernel-61.
    [string]$KernelRadar61 = $(if ($env:REVERBOX_KERNEL) { $env:REVERBOX_KERNEL } elseif ($env:TECHO5_DOT_KERNEL_RADAR_61) { $env:TECHO5_DOT_KERNEL_RADAR_61 } else { Join-Path (Join-Path (Join-Path (Join-Path $PSScriptRoot '..') 'build') 'kernel-61') 'reverbox-kernel-61.zImage-dtb' }),
    # Optional: the sha256 the kernel must have (from its build log), so a stale or swapped file is caught.
    [string]$KernelRadar61Sha256 = '',
    # Its complete source (tools/linux/build-kernel-61.sh --source-tarball), shipped beside it (GPL-2.0).
    [string]$KernelRadar61Source = (Join-Path (Join-Path (Join-Path (Join-Path $PSScriptRoot '..') 'build') 'kernel-61') 'reverbox-kernel-61-source.tar.xz'),
    # The Linux 6.18 kernel (tools/linux/build-kernel-61.sh --linux-618): $env:REVERBOX_KERNEL_618, else build/kernel-618.
    [string]$KernelRadar618 = $(if ($env:REVERBOX_KERNEL_618) { $env:REVERBOX_KERNEL_618 } else { Join-Path (Join-Path (Join-Path (Join-Path $PSScriptRoot '..') 'build') 'kernel-618') 'reverbox-kernel-618.zImage-dtb' }),
    # Optional: the sha256 it must have.
    [string]$KernelRadar618Sha256 = '',
    # Its complete source and the configuration it was built with, as the same build wrote them (GPL-2.0):
    # $env:REVERBOX_KERNEL_618_SOURCE and _CONFIG, else beside each other in build/kernel-618.
    [string]$KernelRadar618Source = $(if ($env:REVERBOX_KERNEL_618_SOURCE) { $env:REVERBOX_KERNEL_618_SOURCE } else { Join-Path (Join-Path (Join-Path (Join-Path $PSScriptRoot '..') 'build') 'kernel-618') 'reverbox-kernel-618-source.tar.xz' }),
    [string]$KernelRadar618Config = $(if ($env:REVERBOX_KERNEL_618_CONFIG) { $env:REVERBOX_KERNEL_618_CONFIG } else { Join-Path (Join-Path (Join-Path (Join-Path $PSScriptRoot '..') 'build') 'kernel-618') 'reverbox-kernel-618.config' }),
    # wpa_supplicant with upstream's updates (tools/linux/build-wpa-supplicant.sh): $env:REVERBOX_WPA_SUPPLICANT.
    [string]$WpaSupplicant = $(if ($env:REVERBOX_WPA_SUPPLICANT) { $env:REVERBOX_WPA_SUPPLICANT } else { Join-Path (Join-Path (Join-Path (Join-Path $PSScriptRoot '..') 'build') 'wpa_supplicant-radar') 'wpa_supplicant' }),
    # The TECHO5 commit the daemon is built from, when its checkout is on another branch: it must be what is
    # checked out there. $env:REVERBOX_TECHO5_COMMIT.
    [string]$Techo5Commit = $env:REVERBOX_TECHO5_COMMIT,
    # bluez-alsa with its crash fix (tools/linux/build-bluealsa.sh -o build/bluealsa): $env:REVERBOX_BLUEALSA.
    [string]$Bluealsa = $(if ($env:REVERBOX_BLUEALSA) { $env:REVERBOX_BLUEALSA } elseif ($env:TECHO5_BLUEALSA) { $env:TECHO5_BLUEALSA } else { Join-Path (Join-Path (Join-Path (Join-Path $PSScriptRoot '..') 'build') 'bluealsa') 'bluealsa' }),
    # The build inputs (docs/building.md): $env:REVERBOX_INPUTS, else inputs/ in this repository.
    [string]$Inputs = $(if ($env:REVERBOX_INPUTS) { $env:REVERBOX_INPUTS } elseif ($env:TECHO5_INPUTS) { $env:TECHO5_INPUTS } else { Join-Path (Join-Path $PSScriptRoot '..') 'inputs' }),
    # Android NDK for building pryon_stream (TECHO5 tools/vendorwake/build.sh): $env:NDK, $env:ANDROID_NDK_HOME, or ~/Android/Sdk/ndk/28.2.13676358.
    [string]$Ndk = $(if ($env:NDK) { $env:NDK } elseif ($env:ANDROID_NDK_HOME) { $env:ANDROID_NDK_HOME } else { Join-Path (Join-Path (Join-Path (Join-Path $HOME 'Android') 'Sdk') 'ndk') '28.2.13676358' }),
    [string]$Go = 'go',
    [switch]$Prerelease,
    # The TECHO5 release the daemon is made from. Reverbox numbers its versions its own way, and add-ons name
    # the oldest TECHO5 they run on, so the daemon is told which one it is (layout.TECHO5Base).
    [ValidatePattern('^v\d+\.\d+\.\d+(\.\d+)?$')][string]$Techo5Base = 'v1.0.117',
    # The sources of the programs the root filesystem carries built from others' sources (Shairport Sync,
    # nqptp; NOTICE) and the Alpine packages' copyleft sources, as tools/linux/reverbox-sources.py packs them:
    # their licenses want the source beside the binaries. Published as reverbox-third-party-sources.tar.gz.
    [string]$ThirdPartySources = '',
    # Build and sign everything into bin\release\<version>, publish nothing.
    [switch]$DryRun,
    # Build everything into bin\release\<version> without the signed manifest: no key, nothing published.
    [switch]$Unsigned
)
$ErrorActionPreference = 'Stop'
if ($Unsigned) { $DryRun = $true }
if (-not $DryRun -and (-not $ThirdPartySources -or -not (Test-Path $ThirdPartySources))) {
    throw "no -ThirdPartySources archive: build it with tools/linux/reverbox-sources.py"
}
$repo = 'kewe87/reverbox'
if ($Version -cnotmatch '^v20\d\d\.([1-9]|1[0-2])\.[1-9]\d*$') {
    throw "-Version $Version is not a Reverbox version: vYEAR.MONTH.COUNT, such as v2026.12.1"
}
$title = "Reverbox $Version"
# A beta says so in its CHANGELOG.md heading ("## <version without v> (Beta)"), and then in its title.
# Only there: a version with a "-" suffix, or a GitHub prerelease, is not found by the stable channel and the
# installer.
$changes = Join-Path (Join-Path $PSScriptRoot '..') 'CHANGELOG.md'
if ((Test-Path $changes) -and
    (Select-String -Path $changes -Pattern "^## $([regex]::Escape($Version.Substring(1))) \(Beta\)" -Quiet)) {
    $title += ' (Beta)'
}
# The tag is the version itself. $Version is also what the daemon is stamped with and what the manifest names:
# Home Assistant offers an update whenever the manifest differs from what a unit reports as running.
$tag = $Version
$root = Resolve-Path (Join-Path $PSScriptRoot '..')
$out = Join-Path (Join-Path (Join-Path $root 'bin') 'release') $Version
New-Item -ItemType Directory -Force $out | Out-Null
if (-not $Unsigned -and (-not $SignKey -or -not (Test-Path $SignKey))) { throw "no release signing key: set REVERBOX_SIGN_KEY or pass -SignKey" }
if (-not (Test-Path $KernelRadar61)) { throw "no Linux 6.1 kernel at ${KernelRadar61}: build it (tools/linux/build-kernel-61.sh) or pass -KernelRadar61" }
# The kernel is GPL-2.0 (LibreEcho-Linux): it ships only with its complete source beside it.
if (-not (Test-Path $KernelRadar61Source)) { throw "no Linux 6.1 kernel source at ${KernelRadar61Source}: build-kernel-61.sh --source-tarball writes it, or pass -KernelRadar61Source" }
# A kernel's source is well over 10 MB: anything smaller is a placeholder or a part of one.
$bytes = (Get-Item -LiteralPath $KernelRadar61Source).Length
if ($bytes -le 10MB) { throw "-KernelRadar61Source $KernelRadar61Source is only $bytes bytes: not a kernel's complete source" }
$py = if ($IsLinux -or $IsMacOS) { 'python3' } else { 'python' }
# A kernel built for another device comes up on that one's device trees, if at all, and leaves no rescue to
# reach, so it is proved to be this one's before anything is built: it must carry its board's config
# (CONFIG_ARCH_MTK_PROJECT, read by tools/image.py, which prints "radar 6.1" for it).
$kernelHash = (Get-FileHash -Algorithm SHA256 $KernelRadar61).Hash.ToLower()
if ($KernelRadar61Sha256 -and $kernelHash -ne $KernelRadar61Sha256.ToLower()) { throw "-KernelRadar61 $KernelRadar61 has sha256 $kernelHash, not $KernelRadar61Sha256" }
$board = (& $py (Join-Path (Join-Path $root 'tools') 'image.py') board $KernelRadar61) -join ''
if ($LASTEXITCODE -ne 0) { throw "could not read the board of -KernelRadar61 $KernelRadar61" }
if (-not $board) { throw "-KernelRadar61 $KernelRadar61 carries no kernel config (CONFIG_IKCONFIG) to tell its board by" }
if ($board -ne 'radar 6.1') { throw "-KernelRadar61 $KernelRadar61 was built for $board, not radar 6.1" }
# The kernel is Rescue Mode's too. One that could not start its initramfs from boot_b, or open an access point,
# would leave every unit without it.
& $py (Join-Path (Join-Path $root 'tools') 'build-rescue.py') --check-kernel $KernelRadar61 | Out-Host
if ($LASTEXITCODE -ne 0) { throw "-KernelRadar61 $KernelRadar61 cannot be the kernel of Rescue Mode (see above): build it with tools/linux/build-kernel-61.sh" }
# Amazon's wake engine runs in a seccomp sandbox (vendorwake-exec), and fails closed without it (#866): a
# kernel left over from before kernel-61-radar.fragment turned it on would ship with no error. So would one
# without the Wi-Fi access point.
foreach ($opt in 'CONFIG_SECCOMP', 'CONFIG_SECCOMP_FILTER', 'CONFIG_MTK_COMBO_WIFI_AP') {
    $v = (& $py (Join-Path (Join-Path $root 'tools') 'image.py') config $KernelRadar61 $opt) -join ''
    if ($LASTEXITCODE -ne 0 -or $v -ne 'y') { throw "-KernelRadar61 $KernelRadar61 has no $opt=y: rebuild it with tools/linux/build-kernel-61.sh" }
}
# Linux 6.18, the kernel of a unit's own boot image. It ships only as one with its configuration and its complete
# source, and only with what a unit needs of it: the wake engine's sandbox and the add-ons' fence.
if (-not (Test-Path $KernelRadar618)) { throw "no Linux 6.18 kernel at ${KernelRadar618}: build it (tools/linux/build-kernel-61.sh --linux-618) or pass -KernelRadar618" }
if (-not (Test-Path $KernelRadar618Source)) { throw "no Linux 6.18 kernel source at ${KernelRadar618Source}: build-kernel-61.sh --linux-618 --source-tarball writes it, or pass -KernelRadar618Source" }
if (-not (Test-Path $KernelRadar618Config)) { throw "no Linux 6.18 kernel configuration at ${KernelRadar618Config}: the build writes it beside the kernel, or pass -KernelRadar618Config" }
$bytes = (Get-Item -LiteralPath $KernelRadar618Source).Length
if ($bytes -le 10MB) { throw "-KernelRadar618Source $KernelRadar618Source is only $bytes bytes: not a kernel's complete source" }
$hash618 = (Get-FileHash -Algorithm SHA256 $KernelRadar618).Hash.ToLower()
if ($KernelRadar618Sha256 -and $hash618 -ne $KernelRadar618Sha256.ToLower()) { throw "-KernelRadar618 $KernelRadar618 has sha256 $hash618, not $KernelRadar618Sha256" }
$board = (& $py (Join-Path (Join-Path $root 'tools') 'image.py') board $KernelRadar618) -join ''
if ($LASTEXITCODE -ne 0 -or $board -ne 'radar 6.18') { throw "-KernelRadar618 $KernelRadar618 was built for '$board', not radar 6.18" }
foreach ($opt in 'CONFIG_SECCOMP', 'CONFIG_SECCOMP_FILTER', 'CONFIG_NETFILTER_XT_MATCH_OWNER') {
    $v = (& $py (Join-Path (Join-Path $root 'tools') 'image.py') config $KernelRadar618 $opt) -join ''
    if ($LASTEXITCODE -ne 0 -or $v -ne 'y') { throw "-KernelRadar618 $KernelRadar618 has no $opt=y: rebuild it with tools/linux/build-kernel-61.sh --linux-618" }
}
& $py (Join-Path (Join-Path $root 'tools') 'image.py') release-618 $KernelRadar618 $KernelRadar618Config $KernelRadar618Source "$root" | Out-Host
if ($LASTEXITCODE -ne 0) { throw "the Linux 6.18 kernel, configuration and source do not belong together (see above): take all three from one run of tools/linux/build-kernel-61.sh --linux-618 --source-tarball" }
# The units' wpa_supplicant, in the root filesystem and, from there, in Rescue Mode.
if (-not (Test-Path $WpaSupplicant)) { throw "no wpa_supplicant at ${WpaSupplicant}: build it (tools/linux/build-wpa-supplicant.sh) or pass -WpaSupplicant" }
& $py (Join-Path (Join-Path $root 'tools') 'image.py') wpa $WpaSupplicant
if ($LASTEXITCODE -ne 0) { throw "-WpaSupplicant $WpaSupplicant lacks upstream's security fixes: build it with tools/linux/build-wpa-supplicant.sh" }
# Rescue Mode is part of every release: its program is built below, its packages have to be here.
if (-not (Get-ChildItem (Join-Path (Join-Path $Inputs 'apks-dot') '*.apk') -ErrorAction SilentlyContinue)) { throw "no rescue packages in $(Join-Path $Inputs 'apks-dot')" }
if (-not (Test-Path (Join-Path $Techo5 'echod'))) { throw "no TECHO5 checkout at ${Techo5}: set TECHO5 or pass -Techo5" }

$branch = "$(git -C $Techo5 branch --show-current)".Trim()  # empty, not null, when detached
# A detached checkout is fine only at this release's tag (rebuilding a release that main has moved past).
$atTag = (-not $branch) -and ((git -C $Techo5 rev-list -n 1 "refs/tags/$tag" 2>$null) -eq (git -C $Techo5 rev-parse HEAD))
$branches = 'main', 'radar-fw'
if ($Techo5Commit) {
    $want = "$(git -C $Techo5 rev-parse --verify --quiet "$Techo5Commit^{commit}")".Trim()
    if (-not $want -or $want -ne "$(git -C $Techo5 rev-parse HEAD)".Trim()) { throw "$Techo5 is not at -Techo5Commit $Techo5Commit" }
} elseif (-not $atTag -and $branch -notin $branches) { throw "$Techo5 is on '$branch', not $($branches -join ', ') or tag $tag" }
if (git -C $Techo5 status --porcelain -- echod cmd tools/vendorwake) { throw "$Techo5 has uncommitted daemon or vendor-wake helper changes; commit them first" }
if (git -C $root status --porcelain -- tools Reverbox.cmd reverbox.sh LICENSE NOTICE) { throw "this repository has uncommitted tool changes; commit them first" }
$commit = (git -C $Techo5 rev-parse --short HEAD).Trim()
$date = if ($env:SOURCE_DATE_EPOCH) { [DateTimeOffset]::FromUnixTimeSeconds([long]$env:SOURCE_DATE_EPOCH).UtcDateTime } else { (Get-Date).ToUniversalTime() }
$date = $date.ToString('yyyy-MM-ddTHH:mm:ssZ', [Globalization.CultureInfo]::InvariantCulture)
$pkg = 'github.com/HuskerMinion/techo5/echod/internal/layout'
$ldflags = "-s -w -X '$pkg.Version=$Version' -X '$pkg.GitCommit=$commit' -X '$pkg.BuildDate=$date'"
# -X says nothing about a name the package does not have: every add-on would then be refused, and what a
# person reads would still name the product TECHO5.
foreach ($name in 'TECHO5Base', 'Product') {
    if (-not (Select-String -Quiet -Pattern "^\s*$name\s*=" -LiteralPath (Join-Path $Techo5 'echod/internal/layout/build.go'))) { throw "$Techo5 has no layout.${name}: build from a TECHO5 checkout of radar-fw" }
}
$product = "-X '$pkg.Product=Reverbox'"
# For the daemon and the Rescue Mode program, which both take these flags. Without -buildid= they carry a Go build
# id that differs between a build on Windows and one on Linux, and nothing else does.
$product += ' -buildid='
$ldflags += " -X '$pkg.TECHO5Base=$Techo5Base' $product"

Write-Host "== building reverbox-echod-arm $Version (TECHO5 $commit)"
$env:GOOS = 'linux'; $env:GOARCH = 'arm'; $env:GOARM = '7'; $env:CGO_ENABLED = '0'
try {
    Push-Location (Join-Path $Techo5 'echod')
    & $Go build -tags 'dot,reverbox' -trimpath -ldflags $ldflags -o (Join-Path $out 'reverbox-echod-arm') ./cmd/echod
    if ($LASTEXITCODE -ne 0) { throw 'daemon build failed' }
    Pop-Location
} finally {
    $env:GOOS = $null; $env:GOARCH = $null; $env:GOARM = $null; $env:CGO_ENABLED = $null
}
# Its units have to take their updates, and the rescue mode its releases, from where this publishes: a
# daemon from another checkout would lead them elsewhere, and nothing else would say so.
$daemon = [Text.Encoding]::GetEncoding(28591).GetString([IO.File]::ReadAllBytes((Join-Path $out 'reverbox-echod-arm')))
if (-not $daemon.Contains("https://github.com/$repo/releases")) { throw "reverbox-echod-arm does not take its updates from https://github.com/$repo/releases: build it from a TECHO5 checkout of radar-fw" }

# The program of Rescue Mode. Its symbols stay out: with them the image is too large for boot_b.
Write-Host "== building reverbox-rescue-arm $Version (TECHO5 $commit)"
if (-not (Test-Path (Join-Path $Techo5 'echod/cmd/techo5-rescue'))) { throw "$Techo5 has no cmd/techo5-rescue: build from a TECHO5 checkout of radar-fw" }
$rescueProgram = Join-Path $out 'reverbox-rescue-arm'
$env:GOOS = 'linux'; $env:GOARCH = 'arm'; $env:GOARM = '7'; $env:CGO_ENABLED = '0'
try {
    Push-Location (Join-Path $Techo5 'echod')
    & $Go build -tags dot -trimpath -ldflags "-s -w $product" -o $rescueProgram ./cmd/techo5-rescue
    if ($LASTEXITCODE -ne 0) { throw 'reverbox-rescue-arm build failed' }
    Pop-Location
} finally {
    $env:GOOS = $null; $env:GOARCH = $null; $env:GOARM = $null; $env:CGO_ENABLED = $null
}
$program = [Text.Encoding]::GetEncoding(28591).GetString([IO.File]::ReadAllBytes($rescueProgram))
if (-not $program.Contains("https://github.com/$repo/releases")) { throw "reverbox-rescue-arm does not fetch releases from https://github.com/$repo/releases: build it from a TECHO5 checkout of radar-fw" }

$env:GOOS = 'linux'; $env:GOARCH = 'arm'; $env:GOARM = '7'; $env:CGO_ENABLED = '0'
try {
    Push-Location $root
    & $Go build -trimpath -ldflags '-s -w -buildid=' -o (Join-Path (Join-Path $root 'bin') 'wmtup') ./cmd/wmtup
    if ($LASTEXITCODE -ne 0) { throw 'wmtup build failed' }
    Pop-Location
} finally {
    $env:GOOS = $null; $env:GOARCH = $null; $env:GOARM = $null; $env:CGO_ENABLED = $null
}

Write-Host "== building vendor-wake helpers (TECHO5 $commit)"
$vwDir = Join-Path (Join-Path $Techo5 'tools') 'vendorwake'
$vwBuild = Join-Path $vwDir 'build.sh'
$vwOut = Join-Path $vwDir 'out'
$pryonOut = Join-Path (Join-Path $root 'bin') 'pryon_stream'
$vwExecOut = Join-Path (Join-Path $root 'bin') 'vendorwake-exec'
if (-not (Test-Path (Join-Path $vwDir 'pryon_stream.c'))) {
    throw "no vendor-wake helper source at ${vwDir}: update the TECHO5 checkout"
}
if ($IsLinux) {
    $prevNdk = $env:NDK
    $env:NDK = $Ndk
    try {
        & bash $vwBuild
        if ($LASTEXITCODE -ne 0) { throw "vendor-wake helper build failed (Android NDK is required; set NDK or pass -Ndk)" }
    } finally {
        $env:NDK = $prevNdk
    }
    Copy-Item (Join-Path $vwOut 'pryon_stream') $pryonOut -Force
    Copy-Item (Join-Path $vwOut 'vendorwake-exec') $vwExecOut -Force
    foreach ($f in 'vendorwake.wasm.gz', 'wasm_exec.js') { Copy-Item (Join-Path $vwOut $f) (Join-Path (Join-Path $root 'bin') $f) -Force }
} else {
    $hostTag = if ($IsMacOS) { 'darwin-x86_64' } else { 'windows-x86_64' }
    $toolchain = Join-Path (Join-Path (Join-Path (Join-Path $Ndk 'toolchains') 'llvm') 'prebuilt') (Join-Path $hostTag 'bin')
    $cc = Join-Path $toolchain $(if ($IsMacOS) { 'armv7a-linux-androideabi21-clang' } else { 'armv7a-linux-androideabi21-clang.cmd' })
    $strip = Join-Path $toolchain $(if ($IsMacOS) { 'llvm-strip' } else { 'llvm-strip.exe' })
    if (-not (Test-Path $cc)) {
        throw "Android NDK clang not found at ${cc} (set NDK or pass -Ndk; vendor-wake helpers are required)"
    }
    if (-not (Test-Path $strip)) {
        throw "Android NDK llvm-strip not found at ${strip} (set NDK or pass -Ndk)"
    }
    New-Item -ItemType Directory -Force $vwOut | Out-Null
    $pryonBuilt = Join-Path $vwOut 'pryon_stream'
    $execBuilt = Join-Path $vwOut 'vendorwake-exec'
    & $cc -Wall -Wextra -O2 -fPIE -pie -o $pryonBuilt (Join-Path $vwDir 'pryon_stream.c') -ldl
    if ($LASTEXITCODE -ne 0) { throw 'pryon_stream build failed' }
    & $strip --strip-all $pryonBuilt
    if ($LASTEXITCODE -ne 0) { throw 'pryon_stream strip failed' }
    # Built for size with the flags TECHO5's own build takes (tools/vendorwake/build-exec.sh), one a line.
    $execFlags = @(Get-Content -ErrorAction Stop (Join-Path $vwDir 'exec-flags.txt') | ForEach-Object { $_.Trim() } | Where-Object { $_ })
    if ($execFlags.Count -lt 2) { throw "no flags in $(Join-Path $vwDir 'exec-flags.txt')" }
    $env:GOOS = 'linux'; $env:GOARCH = 'arm'; $env:GOARM = '7'; $env:CGO_ENABLED = '0'
    try {
        Push-Location (Join-Path $Techo5 'echod')
        & $Go build -trimpath -ldflags '-s -w' @execFlags -o $execBuilt ./cmd/vendorwake-exec
        if ($LASTEXITCODE -ne 0) { throw 'vendorwake-exec build failed' }
        Pop-Location
    } finally {
        $env:GOOS = $null; $env:GOARCH = $null; $env:GOARM = $null; $env:CGO_ENABLED = $null
    }
    # The setup page's reader: the same extractor as WebAssembly, read in the owner's browser.
    $wasmBuilt = Join-Path $vwOut 'vendorwake.wasm'
    $env:GOOS = 'js'; $env:GOARCH = 'wasm'; $env:CGO_ENABLED = '0'
    try {
        Push-Location (Join-Path $Techo5 'echod')
        & $Go build -trimpath -ldflags '-s -w' -o $wasmBuilt ./cmd/vendorwake-wasm
        if ($LASTEXITCODE -ne 0) { throw 'vendorwake-wasm build failed' }
        Pop-Location
    } finally {
        $env:GOOS = $null; $env:GOARCH = $null; $env:CGO_ENABLED = $null
    }
    $wasmBytes = [IO.File]::ReadAllBytes($wasmBuilt)
    $gzOut = [IO.File]::Create((Join-Path (Join-Path $root 'bin') 'vendorwake.wasm.gz'))
    try {
        $gz = New-Object IO.Compression.GZipStream($gzOut, [IO.Compression.CompressionLevel]::Optimal)
        $gz.Write($wasmBytes, 0, $wasmBytes.Length); $gz.Dispose()
    } finally { $gzOut.Dispose() }
    Copy-Item (Join-Path (& $Go env GOROOT) 'lib/wasm/wasm_exec.js') (Join-Path (Join-Path $root 'bin') 'wasm_exec.js') -Force
    Copy-Item $pryonBuilt $pryonOut -Force
    Copy-Item $execBuilt $vwExecOut -Force
}

Write-Host "== root filesystem"
$rootfs = Join-Path $out "reverbox-rootfs-$Version.tar.gz"
& $py (Join-Path (Join-Path (Join-Path $root 'tools') 'linux') 'build-rootfs.py') --daemon (Join-Path $out 'reverbox-echod-arm') --pryon-stream $pryonOut --vendorwake-exec $vwExecOut --release $Version --inputs $Inputs --bluealsa $Bluealsa --wpa-supplicant $WpaSupplicant --out $rootfs
if ($LASTEXITCODE -ne 0) { throw 'building the root filesystem failed' }
# The root filesystem records which release it is, and that is what a unit reports as running once it
# boots. Home Assistant compares it against what the manifest offers and shows an update whenever the
# two differ, so a disagreement here becomes a card no install clears. Proved on the tarball that was
# just built rather than on somebody's unit.
$release = (& tar -xzOf $rootfs etc/techo5-release) -join ''
if ($release -notmatch "reverbox $([regex]::Escape($Version)) ") { throw "the root filesystem says '$release', not $Version" }
# AirPlay 2: build-rootfs.py adds its receiver and nqptp only when bin/ has both, so a worktree without them
# copied in would ship the classic receiver alone.
$inRootfs = @(& tar -tzf $rootfs) -replace '^\./', ''
foreach ($b in 'techo5-shairport-sync', 'techo5-nqptp') {
    if ($inRootfs -notcontains "usr/local/bin/$b") { throw "$rootfs has no usr/local/bin/${b}: copy bin/$b-arm from techo5 (tools/linux/build-shairport-sync.sh) into bin/$b" }
}
foreach ($h in 'pryon_stream', 'vendorwake-exec') {
    if ($inRootfs -notcontains "usr/local/lib/techo5/$h") { throw "$rootfs has no usr/local/lib/techo5/${h}" }
}
if ($inRootfs -notcontains 'usr/local/sbin/techo5-vendor-wake-adopt') { throw "$rootfs has no usr/local/sbin/techo5-vendor-wake-adopt" }

Write-Host "== kernel, rescue packages and checksums"
Copy-Item -Force $KernelRadar61 (Join-Path $out 'reverbox-kernel-61.zImage-dtb')
Copy-Item -Force $KernelRadar61Source (Join-Path $out 'reverbox-kernel-61-source.tar.xz')
Copy-Item -Force $KernelRadar618 (Join-Path $out 'reverbox-kernel-618.zImage-dtb')
Copy-Item -Force $KernelRadar618Source (Join-Path $out 'reverbox-kernel-618-source.tar.xz')
Copy-Item -Force $KernelRadar618Config (Join-Path $out 'reverbox-kernel-618.config')
$apks =Get-ChildItem (Join-Path (Join-Path $Inputs 'apks-dot') '*.apk')
if (-not $apks) { throw "no rescue packages in $(Join-Path $Inputs 'apks-dot')" }
Push-Location (Join-Path $Inputs 'apks-dot')
# With SOURCE_DATE_EPOCH (GNU tar, so not on Windows), no time, owner or order of this machine goes in.
$fixed = @()
if ($env:SOURCE_DATE_EPOCH -and $IsLinux) {
    $fixed = '--sort=name', '--owner=0', '--group=0', '--numeric-owner', '--mode=0644', "--mtime=@$env:SOURCE_DATE_EPOCH"
}
tar @fixed -cf (Join-Path $out 'reverbox-rescue-apks.tar') ($apks | ForEach-Object { $_.Name })
if ($LASTEXITCODE -ne 0) { Pop-Location; throw 'packing the rescue packages failed' }
Pop-Location

# The program people download and double-click, from the committed files.
& $py (Join-Path (Join-Path $root 'tools') 'program-zip.py') --version $Version --out $out
if ($LASTEXITCODE -ne 0) { throw 'packing the program failed' }

if (-not $Unsigned) {
    Write-Host "== signed manifest"
    Push-Location (Join-Path $Techo5 'echod')
    $from = "https://github.com/$repo/releases/download/$tag"
    & $Go run ./cmd/mkmanifest -version $Version -title $title -notes $Notes `
        -release-url "https://github.com/$repo/releases/tag/$tag" -from $from `
        -arm-dot (Join-Path $out 'reverbox-echod-arm') -rootfs-arm-dot $rootfs `
        -expires $ManifestExpires `
        -asset (Join-Path $out 'reverbox-kernel-618.zImage-dtb') `
        -asset (Join-Path $out 'reverbox-kernel-61.zImage-dtb') `
        -asset (Join-Path $out 'reverbox-rescue-apks.tar') `
        -asset (Join-Path $out 'reverbox-rescue-arm') `
        -asset (Join-Path $out "Reverbox-$Version.zip") `
        -out (Join-Path $out 'manifest.json') -sign-key $SignKey
    if ($LASTEXITCODE -ne 0) { Pop-Location; throw 'mkmanifest failed' }
    Pop-Location
    Get-Content (Join-Path $out 'manifest.json')
}

$names = 'reverbox-echod-arm', "reverbox-rootfs-$Version.tar.gz", 'manifest.json', 'manifest.json.sig', 'reverbox-kernel-618.zImage-dtb', 'reverbox-kernel-618-source.tar.xz', 'reverbox-kernel-618.config',
    'reverbox-kernel-61.zImage-dtb', 'reverbox-kernel-61-source.tar.xz', 'reverbox-rescue-apks.tar',
    'reverbox-rescue-arm', "Reverbox-$Version.zip"
if ($ThirdPartySources) {
    Copy-Item $ThirdPartySources (Join-Path $out 'reverbox-third-party-sources.tar.gz') -Force
    $names += 'reverbox-third-party-sources.tar.gz'
}
if ($Unsigned) { $names = $names | Where-Object { $_ -notlike 'manifest.json*' } }
# SHA256SUMS: for checking a download by hand. The installer checks the kernel and the rescue packages
# against the signed manifest instead, which names them all: nothing signs this file, so it is no
# check against whoever served the files it describes.
$sums = $names | ForEach-Object { "$((Get-FileHash -Algorithm SHA256 (Join-Path $out $_)).Hash.ToLower())  $_" }
[IO.File]::WriteAllText((Join-Path $out 'SHA256SUMS'), ($sums -join "`n") + "`n")
$assets = ($names + 'SHA256SUMS') | ForEach-Object { Join-Path $out $_ }
if ($DryRun) {
    Write-Host "Dry run: release files are in $out; nothing published."
    return
}
# The dev channel (below) is a release of its own that has to be there. Asked before anything is published:
# found missing afterwards, the release would be out and the script stopped halfway.
& gh release view dev --repo $repo *> $null
if ($LASTEXITCODE -ne 0) { throw "no 'dev' release found on $repo, so nothing was published. Create it once (gh release create dev --repo $repo --prerelease --title dev --notes ""Development channel.""), then run this again" }
Write-Host "== release $tag on $repo"
# The kernels' bases, the commits tools/linux/build-kernel-61.sh starts from.
$linux61 = "Reverbox's own builds: for 6.1, LibreEcho-Linux, commit a3a6a409aacb80c93712b0f05229ac61f51c8759 (https://github.com/aslater3/LibreEcho-Linux), with Linux stable 6.1.196 and Reverbox's own changes; for 6.18, its commit a326a25f916cb11d9f43236043e9da7b7fca6829, with Linux stable 6.18.71 and Reverbox's own changes"
$Notes += "`n`nThis release is for the Echo 2nd gen only. Its kernels (reverbox-kernel-618.zImage-dtb, Linux 6.18, and reverbox-kernel-61.zImage-dtb, Linux 6.1; GPL-2.0) are $linux61; their complete source is attached to this release as reverbox-kernel-618-source.tar.xz and reverbox-kernel-61-source.tar.xz. Rescue Mode runs on the Linux 6.1 kernel."
$ghArgs = @('release', 'create', $tag) + $assets + @('--repo', $repo, '--title', $title, '--notes', $Notes)
# A version with a suffix (-rc.1, -beta) is a prerelease whether or not -Prerelease was given: GitHub
# otherwise makes it /releases/latest, which is what the installer and every unit's updater follow.
if ($Prerelease -or $Version -match '-') { $ghArgs += '--prerelease' }
& gh @ghArgs
if ($LASTEXITCODE -ne 0) { throw 'gh release create failed' }
# The dev channel moves forward with every release, stable ones too, so it never offers something
# older than a unit already runs: Install then refuses it and the card never clears (techo5 issue #42).
# It never moves back: a stable release after a newer prerelease leaves dev on the prerelease. Its
# manifest names this release's own files, so only the manifest and its signature move.
function Get-VersionRank([string]$v) {
    if ($v -notmatch '^v?(\d+)\.(\d+)\.(\d+)(?:\.(\d+))?(?:-([0-9A-Za-z.]+))?') { return $null }
    # A missing fourth number is 0, as the daemon ranks it (TECHO5 version.go).
    [pscustomobject]@{ Core = [version]"$($Matches[1]).$($Matches[2]).$($Matches[3]).$([int]$Matches[4])"; Pre = $Matches[5] }
}
function Test-VersionNewer([string]$a, [string]$b) {
    $x = Get-VersionRank $a; $y = Get-VersionRank $b
    if (-not $x -or -not $y) { return $true }
    if ($x.Core -ne $y.Core) { return $x.Core -gt $y.Core }
    if (-not $x.Pre) { return [bool]$y.Pre }
    if (-not $y.Pre) { return $false }
    return [string]::CompareOrdinal($x.Pre, $y.Pre) -gt 0
}
$devVersion = $null
try { $devVersion = ((& gh release download dev --repo $repo -p manifest.json -O - 2>$null) -join "`n" | ConvertFrom-Json).version } catch { }
if (-not $devVersion -or (Test-VersionNewer $Version $devVersion)) {
    & gh release upload dev (Join-Path $out 'manifest.json') (Join-Path $out 'manifest.json.sig') --repo $repo --clobber
    if ($LASTEXITCODE -ne 0) { throw "published, but the dev channel was not updated: upload manifest.json and manifest.json.sig to the dev release by hand" }
    Write-Host "dev channel: $Version (was $devVersion)"
} else {
    Write-Host "dev channel left on $devVersion, which is newer than $Version"
}
Write-Host "published: https://github.com/$repo/releases/tag/$tag"
