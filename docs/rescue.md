# Rescue Mode: how it works

This page describes the internals of Rescue Mode. To use it, follow the wiki guide, in
[English](https://github.com/kewe87/reverbox/wiki/Rescue-Mode) or
[German](https://github.com/kewe87/reverbox/wiki/Rettungsmodus).

An Echo 2nd gen has no button combination that reaches a recovery mode without opening the case. If Reverbox's boot
image or its kernel does not come up, nothing on the unit helps. Rescue Mode is a second, small system in `boot_b`
(p11), where Fire OS's boot image is otherwise. It is part of every install and of the change to Linux 6.18. No update
from Home Assistant touches it. It opens a Wi-Fi network and a page to repair the unit with, and SSH besides.

**Reverbox: Linux 6.18; Rescue Mode: Linux 6.1** ([building it](#building-it)). The 6.1 kernel has no USB console: where
this page mentions one, it is that of a Rescue Mode an earlier build set up on the older kernel.

A unit without it starts Reverbox the same way; only the way to repair it without opening it is missing. What has been
tested is listed under [known limitations](#known-limitations).

Two names are easy to confuse. **Rescue Mode** is the system in `boot_b`. The **fallback environment** is a minimal shell
inside Reverbox's own boot image in p12, used when there is nothing to start.

## Setting it up

The installer does it: one run of `tools/install.py` sets up Reverbox and Rescue Mode
([step 4](install.md#step-4-install-reverbox)). Nothing to build, and no second tool. What happens:

1. The installer sets it up without asking, also without a terminal and with `--for-someone-else`; then it names the
   file with the password, which you give to the new owner. There is no flag to leave it out
   ([installer flags](details.md#installer-flags)). Where it cannot be set up, the installer stops before it writes
   anything.
2. It takes the kernel and the program from the signed release, reads the Wi-Fi firmware off your Echo and builds the
   image for this one unit. It saves what `boot_b` holds in `backups/<serial>/`, writes the image, and reads it back;
   if that differs, the old contents go back. If any of this fails, Reverbox is installed all the same, and the
   installer reports the install as incomplete, and says why and how to finish it.
3. It asks the Echo to test it. After the first healthy start, `boot.sh` clears the bootloader message and restarts
   once, into `boot_b`. Rescue Mode leaves a mark, and goes back to Reverbox by itself. Only when both marks are
   there for this very image does the Echo count on it (`rescue-fixed`). The installer says **ready** only when the
   Echo itself says that it counts on it. Linux 6.1 has no USB console to hear that on, so the installer says that it
   could not tell from this computer, and how to ask over SSH. Being back on your network is no proof. With
   `--for-someone-else` the test waits until the new owner has set the Echo up, and is made at the next healthy
   start.
4. A test that does not pass is never repeated by itself: one test for each image written. Reverbox runs as it does
   without Rescue Mode. **If the Echo stays dark for more than five minutes, pull the power plug, hold volume up and
   plug it in again.**

The test is asked for by the file `/store/techo5/rescue-probe`, which holds `pending`, `running` or `failed` and the id
of the image. Running the installer again from TWRP finds a Rescue Mode that is already there: the current one is kept,
and one that never passed its test is written again. A newer one is offered with the same password; where the one
there has passed its test, the answer is no unless you say yes. One an earlier build set up on the older 3.18 kernel is
offered to be replaced with yes as the answer.

**On a unit installed already,** `tools/update-boot.py` does it over SSH on the way to Linux 6.18
([updating the boot image](details.md#updating-the-boot-image)). A current Rescue Mode that the unit counts on is left
alone. A missing or older one is written, keeping the password, and tested on the unit in the same run. Linux 6.18 is
written only after that test has passed.

The rest of this page is how it works. [Building it](#building-it) and [installing it](#installing-it) by hand are for
adding it over SSH without changing the kernel, or for a kernel or a program of your own.

## Which system starts

The unlock's loader (kaeru) reads the bootloader message in `misc` and clears it at the same time:

| Message | What starts |
| --- | --- |
| `boot-recovery` | p12 (`recovery`): Reverbox |
| empty | slot B, p11 (`boot_b`): Rescue Mode |

Without Rescue Mode, p12's init writes the message again as its first act. With it, that would be an endless loop
of a system that hangs right after, so the message is written only once the start is healthy (`boot.sh`, about 90
seconds in, or later when the daemon takes longer to stay up). A start that hangs, crashes or loses power before that
comes up in p11 next.

A start can also hang without ever ending: the kernel feeds the hardware watchdog itself, so the unit does not restart
when only userspace is stuck. With Rescue Mode installed, init therefore leaves a guard running that restarts the
unit when the start has not reported itself healthy after 15 minutes (`START_MINUTES` on the kernel command line). The
time starts anew while `/run/techo5/hold` holds the daemon off for maintenance. The guard cannot help when the kernel
hangs before init has got that far. Then pull the plug: p11 starts.

One case differs. On a new installation, Linux 6.18 is on trial before Rescue Mode has been tested. A start lost then
does not lead into the untested system: the next start is p12 again. After five starts without a healthy one, p11 gets
its turn.

p12 counts on Rescue Mode only when both are there: the name `TECHO5-RESCUE-1` in the header of the image in p11,
and the file `/store/techo5/rescue-fixed`. If the store cannot be read, the name alone is enough. Nothing checks at a
start whether the whole image in p11 is good. It does not have to: the file is only there once that image has run on
this unit, and it is removed before p11 is written again ([installing it](#installing-it)).

In p11, `init-rescue` asks `techo5-rescue decide`:

1. A new boot image was on trial (`boot-trial`) and this is the second return: the last good one (`linux-prev.img`) is
   written back to p12 and compared, and Reverbox starts from it.
2. Otherwise, up to four times: back to Reverbox.
3. After that, or when p12 holds no boot image: the unit stays in Rescue Mode.

p12's init can also find nothing to start: there is no system in either slot, or the store does not mount after five
tries. It then hands over with `TECHO5-RETURN 98`. If a boot image is on trial, that one has failed, and the last good
one is put back at once. Otherwise the unit stays in Rescue Mode, and the counts go back to 0, so turning it off
and on is an ordinary start again: what was wrong may have been gone in a moment. Rescue Mode repairs a damaged
store with `e2fsck` before it mounts it.

If there is a system but no start of it was ever healthy, five in a row, it hands over with `TECHO5-RETURN 4 not healthy`.
Four is the count after which the unit stays in Rescue Mode (3. above), so the page says that several starts failed,
and a boot image on trial is replaced here too.

As soon as Rescue Mode runs, both are gone. If p12's init still finds one of them, p11 did not start. Then it does
without Rescue Mode, as on a unit that has none, and starts its own fallback environment (Wi-Fi and SSH) if it still
finds nothing to boot. So holding volume up at power-on, which starts p12, leads there even with a p11 that does not start.

If mounting a filesystem crashes Rescue Mode twice in a row, it leaves that one out once. The start after that tries
it again.

Wi-Fi can also crash it later, as the unit's own network opens or somebody joins it. So a start counts until the page has
run for ten minutes. After two starts that did not get there, the next one opens no network of its own and joins only one
the unit knows. After a third, the next one has no Wi-Fi at all, and only turning it off and on is left (a Rescue Mode
on the older kernel still has its USB console). The one after that tries everything again. Pulling the plug within the ten minutes counts too: if the network of Rescue Mode does not appear after
several short starts, turn the unit off and on twice more. A healthy start of Reverbox clears the count.

`techo5-rescue decide --misc <device> --store <dir> --p12 <device>` answers with its exit code: 0 back to p12 (it has
written the message), 10 stay, anything else is an error, and stays. Exit code 0 is only believed once the message can be
read back. `techo5-rescue serve --root <dir>` is the page. If it dies five times, a shell on SSH is what is left.

- `reverbox-rescue-now` on the running unit restarts it into Rescue Mode.
- `reverbox-retry` in a shell of Rescue Mode goes back to Reverbox.

A kernel that only crashes after the start was healthy starts p12 again each time. Use `reverbox-rescue-now` for that.

**Whoever writes p12 on the running unit clears the message first,** and writes it again only once p12 has been read back.
The message is there while Reverbox runs, so a power cut in the middle of the write would otherwise start half an image.
With the message cleared, p11 starts and can put it right. On a unit with Rescue Mode these do so:

- `update-boot.py` also puts the new image on trial: `linux-prev.img`, then `boot-trial` with the image's sha256, then
  `TECHO5-RETURN 0`, then the message is cleared, and p12 is written last. If the new image does not come up three times,
  the previous one is put back.
- `to-twrp` and `back-to-linux.sh`. TWRP never reports itself healthy: turned off and on, the unit goes back to it four
  times and then stays in Rescue Mode.
- `install.py`, on a unit in TWRP. The message is cleared before the boot image is written and is the last thing the
  installer writes.

`to-android` refuses, since there is no Fire OS to start. `reverbox-retry` in p12's own fallback environment clears both
counts and asks for p12 again.

## What is kept in misc

512-byte blocks. The A/B records in block 1 are never touched.

| Block | Contents | Written by |
| --- | --- | --- |
| 0 | the bootloader message | `boot.sh`, `techo5-rescue` |
| 14 | `TECHO5-TRIES n`, p12's failed starts | p12's init, `boot.sh` |
| 15 | `TECHO5-RETURN n`, returns to p11; 98: p12 found no system; `4 not healthy`: no start of p12 was ever healthy; 99: stay there | `techo5-rescue`, `boot.sh`, p12's init (98, `4 not healthy`), `reverbox-rescue-now` (99), `init-rescue` (`4 rescue` for `4 not healthy`) |
| 16 and on | how far p12's init got | p12's init |
| 383 | `TECHO5-MOUNT`, the filesystem being mounted and the starts whose Wi-Fi has not run for ten minutes, so that what crashes the kernel is left out | `init-rescue`, `boot.sh` (back to 0) |
| 384 to 415 | how far Rescue Mode got; the first names the image that ran, and so does the one for going back to p12 | `init-rescue` |

## Any firmware in p12

What counts for Rescue Mode is the signature on the firmware, not which firmware it is. Nothing here looks at
a product name or a version: p12 only has to start with an Android boot image header. For the two to work together, a
firmware

- fits into p12 as an Android boot image, 16 MiB at most;
- never writes p11, nor the A/B records in block 1 of `misc`;
- reports itself healthy once a start has succeeded, and not before. In this order, each block of 512 bytes padded with
  zeros:
  1. block 14 (byte 7168): `TECHO5-TRIES 0 healthy` and a line feed. Only Reverbox reads it; all zeros do as well;
  2. if `/techo5/boot-trial` is on p15 (ext4) and was there when this start began: delete it. It names the boot image on
     trial, and that has now passed;
  3. block 15 (byte 7680): `TECHO5-RETURN 0 healthy` and a line feed, or all zeros. Then `sync`;
  4. the first 32 bytes: `boot-recovery`, the rest zeros. Then `sync`. This comes last: with it, the next start is p12
     again;
- restarts by itself when a start hangs. Rescue Mode only gets its turn at the next start.

In a shell, step 3 and 4 are:

```
printf 'TECHO5-RETURN 0 healthy\n' | dd of=/dev/mmcblk0p8 bs=512 seek=15 count=1 conv=notrunc,sync; sync
printf boot-recovery | dd of=/dev/mmcblk0p8 bs=32 count=1 conv=notrunc,sync; sync
```

A firmware that never reports is started five times, and then the unit stays in Rescue Mode.

To ask for Rescue Mode, write `TECHO5-RETURN 99` and a line feed to block 15, `sync`, fill the first 32 bytes with
zeros, `sync`, and restart.

## Building it

**Only for a kernel or a program of your own, or to add it by hand.** The installer builds the image itself, and a
release carries the kernel (`reverbox-kernel-61.zImage-dtb`) and the program (`reverbox-rescue-arm`), with
the kernel's source. By hand, take those two from the release or build your own.

The kernel is the Linux 6.1 one `tools/linux/build-kernel-61.sh` builds (see [building.md](building.md) for what that
needs), as it is: the loader adds a word that tells a kernel in a boot slot to ignore its initramfs, and this one does
not know it. Its Wi-Fi driver has to have the access point, or Rescue Mode could open no network of its own; the
builder below refuses a kernel without it. The image gets the header of the unit's own recovery image
(`backups/<serial>/recovery.img`), which is how Reverbox starts that kernel from p12.

Then the program `techo5-rescue` for 32-bit ARM (`GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -tags dot
-ldflags "-s -w -X 'github.com/HuskerMinion/techo5/echod/internal/layout.Product=Reverbox'"` of TECHO5's
`echod/cmd/techo5-rescue`; with its symbols left in, the image is too large for `boot_b`), and the Wi-Fi firmware
from the unit itself. It may not be published, so no release has it. With the unit's SSH switch on:

```
mkdir firmware
ssh root@<address> tar -C /store/techo5/firmware -cf - . | tar -C firmware -xf -
```

And the image, from these and the installer's backup of the unit:

```
python3 tools/build-rescue.py --serial <serial> --backups backups --rescue reverbox-rescue-arm \
    --kernel <folder>/reverbox-kernel-61.zImage-dtb --firmware firmware
```

It calls itself "Rescue Mode", on its page and in the name of its Wi-Fi network (`Rescue-Mode-` and four characters).
`--name "Kitchen rescue"` puts another name in place of that whole one: up to 16 letters, digits, hyphens and spaces.

It writes `backups/<serial>/reverbox-rescue.img`, at most 16 MiB. The image is for this one unit and holds the password
of the network of Rescue Mode, made up new for each image. Do not pass it on. The password is not printed. It is written to
`backups/<serial>/rescue-password.txt` on this computer (`--password-file` for another place), and Rescue Mode also
stores it on the unit as `/data/misc/echolocal/rescue-password`, readable for root alone.

## Installing it

By hand, on a unit that already runs Reverbox: `tools/install-rescue.py` does it over SSH in separate steps, because
nothing but a real start proves that the loader starts this image. Until then the unit does not count on it.
`remove` here also takes out a Rescue Mode the installer or `update-boot.py` set up. Each step takes `--serial <serial> --address <address>`, and
`--dry-run` names every write without making one.

Should p11 not start, holding volume up at power-on is the way back. One unit has shown that this works with an empty
message, but try it on yours first, while Fire OS is still in `boot_b`: clear the message as in step 2 below, pull the
plug, and plug it in again with volume up held. Reverbox has to start. If Fire OS starts instead, do not go on.

1. `write` checks that it is this board and this unit, that p11 is `boot_b` and p12 `recovery`, that the loader's slot is
   `_b`, and that the running start is healthy (the message is `boot-recovery`: a power cut then starts Reverbox, not
   p11). It saves p11 on the computer and compares the copy. Then it removes `rescue-fixed`, writes the image to p11,
   reads it back from the flash, and puts the old contents back if it differs. Each write gives the image an id of its
   own, in 12 bytes of its header that nothing else reads. The unit starts as before.
2. Start it once, by hand. On the unit:

   ```
   dd if=/dev/zero of=/dev/mmcblk0p8 bs=32 count=1 conv=notrunc; sync; reboot
   ```

   This start is a real one: before it goes back, Rescue Mode already checks the store (p15) with `e2fsck` and
   repairs it if it is damaged. It writes a mark as it starts and another as it goes back to Reverbox by itself. Wait until
   Reverbox is up again. This can be done any number of times: a healthy start clears the count of returns. If nothing
   happens for a few minutes, p11 does not start: pull the plug and hold volume up while plugging it in again, which
   starts Reverbox, and run `remove`.
3. `check` compares both marks in `misc` with the id in p11, so those of an earlier write do not count, and that with the
   image on the computer. It writes nothing.
4. `arm` does the same and then stores the password on the unit, replaces `/store/techo5/back-to-linux.sh` with the
   current one (the copy an earlier installer left there does not know Rescue Mode), and creates
   `/store/techo5/rescue-fixed` last. From the next healthy start on, the unit counts on Rescue Mode.

`remove` removes `rescue-fixed` first, then puts back what p11 held before from the backup, in the same way as `write`,
and removes the copies of the password and of the Wi-Fi network that were made for Rescue Mode.

A new image goes in with `write` over the old one, and the same steps after it. The program writes no other partition:
never p12, nor `misc`, nor any of the loader's. Each step on the unit compares the serial number again first.

## A newer kernel

No update from Home Assistant writes p11, so Rescue Mode keeps the kernel it was built with until somebody puts
another one there. That never happens by itself: a kernel that does not start in p11 cannot be put right from
outside the unit. `update-boot.py`, on its way to Linux 6.18, puts the release's Rescue Mode there when the one in
p11 differs from it, also over one of your own. To put a kernel of your own there:

1. Run that kernel on the unit from p12 first, as Reverbox's own kernel, with its Wi-Fi and, for the network of Rescue Mode, its
   access point working.
2. [Build](#building-it) the image with it.
3. `write` it over the old one. `write` removes `rescue-fixed` first, so from here the unit counts on p11 no longer.
4. Start it once, by hand (step 2 of [installing it](#installing-it)), and use its page and its own Wi-Fi network while it
   runs.
5. `check`, then `arm`.

If it does not start, the loader has cleared the message already and does not go back to p12 by itself: each start after
that tries p11 again. Holding volume up at power-on starts p12, and from there `write` puts the old image back into p11.
Keep that image, and do [the volume-up test](#installing-it) before the first `write`, not after.

## Known limitations

The parts above are tested on a computer, against a model of the boot chain (`tools/rescue_tests.py`). On devices:

- On two units, the 6.1 build of Rescue Mode has started from `boot_b` and gone back to p12 by itself. On one of them it
  has also joined the known Wi-Fi, shown its page and gone back with its retry command.
- On two units, `update-boot.py` has set it up and tested it over Wi-Fi.
- The way the installer sets it up has not run on a unit yet.
- Its own Wi-Fi network has not been tested on 6.1 yet.
- It has not yet repaired a unit in a real emergency.
