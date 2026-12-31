# Rescue mode on the Echo Show 5 and 8

For the 2nd gen Echo Show 5 (cronos, on its 6.18 kernel) and Echo Show 8 (athena). When a Show has lost its
Wi-Fi, or no system starts, it shows on its screen what to do, and a phone can give it another network or new
firmware. The USB serial console of the Show 8 and the initramfs of the Show 5 stay as they were.

## What a user sees

- The screen: the Reverbox ring, the name and address of the network to use, a QR code that joins it or a
  sentence about what to do first, and two choices: **enter Wi-Fi** and **install firmware again**. German and
  English, starting in the screen language the device is set to. The page a phone
  opens takes that language too, until one is picked on the page; with none set on the device, the browser's.
- Its own network, `Reverbox Rescue Mode <number>`, is open and is only there when asked for. Nothing on it can
  be changed until somebody taps **Allow** on the screen or presses a volume key to approve that phone.
- The page is at `http://192.168.77.1/` on that network, or at the address the screen shows on the home network.
- A question or a job that appears by itself takes no touch for 1.5 seconds, nor from a finger that was down
  before; the page under it waits as long once it is gone. "Not now" keeps a button to get the question back.
- A download can be cancelled, says when the Wi-Fi is gone, and is given up after 5 minutes without anything
  arriving. While something is written there is no cancel: the screen says to leave the device plugged in, and
  after 15 minutes what to do if it does not end.
- More than five networks are shown in parts, with **More** to go on.

## When it starts

| Trigger | Show 5 | Show 8 |
| --- | --- | --- |
| No slot can start | yes | yes |
| `slotctl rescue` | yes | yes |
| Both volume keys held after the logo | yes | no |
| 15 minutes without Wi-Fi (switch in Home Assistant) | yes | yes |

The last one is taken only by a start that had the loader: it leaves `/run/rescue-loader` (the Show 5 when the
package is there too, so restart once after installing it). Files in the store alone do not count, since a Show 8
that fell back to `/init.prev` still has them. It needs Wi-Fi to have worked once with the package installed, is held off by music, timers, calls,
updates, Wi-Fi setup and an alarm in the next 12 hours, and gives up after four tries that did not help. A
rescue system reached that way goes back by itself once it finds a known network.

Without the package in the store every start is the one from before.

## Parts

| Part | Where | What |
| --- | --- | --- |
| Loader | Show 5 ramdisk `/lib/rescue-loader.sh`, Show 8 store `/usr/local/lib/` | checks and starts the package, with time limits |
| Check | `t5-sigverify rescue check\|unpack` | signature, board, size and hash; built with `-tags reverbox` |
| Package | store `/techo5-rescue/` | `manifest.json`, `manifest.json.sig`, `rescue.tar.gz` |
| Program | `cmd/techo5-rescue` | page and screen; in the package |

## Building

```sh
cd echod
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -tags reverbox -ldflags "-s -w \
  -X github.com/HuskerMinion/techo5/echod/internal/layout.Product=Reverbox" -o ../techo5-rescue ./cmd/techo5-rescue
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -tags reverbox -ldflags "-s -w" \
  -o ../t5-sigverify ./cmd/t5-sigverify
cd ..
python3 tools/build-rescue-show.py --rootfs ROOTFS-OF-THAT-SHOW.tar.gz --program techo5-rescue -o rescue.tar.gz
(cd echod && go run ./cmd/mkrescue -package ../rescue.tar.gz -version vX -boards athena -key SEEDFILE -out ../dist)
```

Going to the rescue system after 15 minutes without Wi-Fi needs two scripts in the Show's root filesystem,
and reinstalling it from there needs `T5_ROOTFS_KEY=arm-<board>` in its `etc/techo5/device.conf`. A package
made from an older root filesystem does not have them, so every Show package ends with:

```sh
python3 -B tools/rescue_rootfs.py add ROOTFS.tar.gz OUT.tar.gz
python3 -B tools/rescue_rootfs.py check OUT.tar.gz     # exit status 1 and the names, if something is missing
```

`tools/repack_show.py BASE.tar.gz DAEMON OUT.tar.gz --version vX` makes such a package from an older one and a
newly built daemon, with both steps in it.

The boot needs the loader once:

- Show 5: build the release boot image with `T5R_SIGVERIFY=/path/to/t5-sigverify` (tools/linux/mt8163/kernel/build.sh).
- Show 8, new install: the same variable for `tools/linux/athena/mkstore.sh`.
- Show 8, already set up: `tools/linux/athena/update-init`, below.

## Getting the loader onto a Show 5

The loader is in the ramdisk of the boot image, and a cronos has one boot partition: there is no second boot
slot to try an image in. The image travels with a system, as its `usr/share/techo5/kernel/boot-cronos.img`
and `.sha256`, on the same kernel and modules as before:

- An update writes it by itself. A system installed by hand needs `techo5 tools kernel stage
  /store/slots/<new> <old>` before the restart.
- It is on trial for three starts. The image it replaced stays on userdata and comes back by itself when the
  system never settles, or by hand with `techo5 tools kernel restore` (which also keeps the new one from being
  written again).
- The trial is counted by the started system. An image whose ramdisk fails before that is **not** put back:
  the device restarts over and over, and only USB helps (hold Volume Down at power-on for fastboot, then
  `fastboot flash boot <saved image>` and `fastboot continue`; docs/install.md). Have the cable and the saved
  image at hand before the first such start.

A release that should bring the loader therefore needs it in the boot image inside its cronos root filesystem;
a root filesystem that only takes programs out of TECHO5's (tools/reverbox_rootfs.py) keeps TECHO5's image,
without it.

## The release the Shows take firmware from

"Reinstall firmware" reads the same signed `manifest.json` as the updater, one for all devices, and takes the
entry under the board's own key: `arm-athena` (Show 8), `arm-cronos618` (Show 5), beside `arm-dot` for the Dot.
The file names are free; the manifest says them. `cmd/mkmanifest` takes them as `-rootfs-arm-athena
reverbox-rootfs-athena-<version>.tar.gz` and `-rootfs-arm-cronos618 reverbox-rootfs-cronos618-<version>.tar.gz`.
While the release has none, the device says so and changes nothing.

## Installing the package

On the device, with the three files of `dist` in `/tmp/pkg`:

```sh
slotctl rw
mkdir -p /store/techo5-rescue && cp /tmp/pkg/* /store/techo5-rescue/
slotctl ro
```

Removing that folder turns the rescue system off.

## Updating /init on a Show 8

```sh
python3 tools/build-rescue-show.py --boot --sigverify t5-sigverify -o boot.tar.gz
(cd echod && go run ./cmd/mkrescue -package ../boot.tar.gz -version vX -boards athena -key SEEDFILE -out ../dist-boot)
# on the device, with update-init and dist-boot copied there, and a t5-sigverify that already runs:
T5R_VERIFY=/tmp/t5-sigverify sh /tmp/update-init /tmp/dist-boot /store
```

The old `/init` stays as `/init.prev`. The new one is on trial: if its first start never gets to hand over to a
slot, the next start runs the old one, so pulling the plug once is the way back. `/init` not parsing is refused
before anything is written. A new `/init` that is broken above its guard (the lines marked `init-trial-guard`)
has no way back; keep that part as it is.

## Limits

- The rescue system installs firmware only for the kernel the device runs: a Show 5 on an older kernel build
  refuses a newer release and says so. It does not install kernels or boot images.
- The package is not updated with the firmware; install a newer one by hand.
- The open network is open: anybody near can join it and see the page. Changing anything needs the key.

## Tests

```sh
(cd echod && go test -tags reverbox ./internal/rescue/... ./internal/feature/rescuewatch/ ./cmd/t5-sigverify/)
python3 -B tools/test_rescue_show.py     # loader, the two inits' hooks, package, access point
python3 -B tools/test_update_init.py     # update-init and the guard in /init
python3 -B tools/test_rescue_now.py      # going there from the running system
T5R_PICTURES=/some/folder go test -tags reverbox ./echod/internal/rescue/panel/   # every screen as a PNG
```
