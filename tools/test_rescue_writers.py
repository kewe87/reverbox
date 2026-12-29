#!/usr/bin/env python3
"""Everything besides the start itself that writes p12 or the bootloader message of an Echo 2nd gen, on the modelled
unit (tools/rescue_sim.py): update-boot.py, to-twrp, back-to-linux.sh, install.py and reverbox-retry; what
install-rescue.py writes to p11; the rescue system install.py sets up, with the test start the unit then makes; and the
change of an Echo from TECHO5 Dot to Reverbox over Wi-Fi (reverbox_switch.py), from end to end. With the
rescue system in boot_b (docs/rescue.md) none of them leaves half an image in p12 that a start would be sent to,
wherever the power goes. Without it they write what they always wrote.

    TECHO5_BUSYBOX=/path/to/busybox.static python3 tools/test_rescue_writers.py

The settings of tools/test_rescue_chain.py apply here too.
"""
import hashlib
import importlib.util
import io
import os
import re
import sys
import tarfile
import unittest

import rescue_sim as sim
from test_rescue_chain import FIREOS, STEP, Case

HERE = os.path.dirname(os.path.abspath(__file__))
OLD, NEW, TWRP = sim.image(b'OK'), sim.image(b'OK new'), sim.image(b'TWRP')
NONE = {'p11': FIREOS, 'fixed': False}  # a unit without the rescue system


def tool(name):
    spec = importlib.util.spec_from_file_location(name.replace('-', '_'), os.path.join(HERE, name + '.py'))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def source(*path):
    with open(os.path.join(sim.LINUX, *path), encoding='utf-8') as f:
        return f.read()


def p12(flash):
    with open(os.path.join(flash.path, 'p12'), 'rb') as f:
        return f.read()


# dd, that spoils what it has written to p12 from the files named: a flash that does not keep it.
SPOILED = '''dd() {
	/bin/dd "$@"
	case "$*" in %s) printf x | /bin/busybox-real dd of=/dev/mmcblk0p12 bs=1 seek=5000 conv=notrunc 2>/dev/null ;; esac
}
'''


class Writers(Case):
    def unit(self, **kw):
        """A unit that is up, with the rescue system."""
        kw = dict({'tries': 'TECHO5-TRIES 0 healthy', 'returns': 'TECHO5-RETURN 0 healthy'}, **kw)
        return self.flash(**kw)

    def cut_command(self, flash, command, whole, ends):
        """Cuts the power everywhere in command. Every start after that ends in one of ends, and p12 then holds one
        of the images whole. While it does not, no start is sent there. Returns command's own whole run."""
        halves = 0
        for what, left in self.machine().command_cuts(flash, command, self.pool):
            if not isinstance(what, str):
                self.assertEqual(halves > 0, any('of=/dev/mmcblk0p12' in line for line in what.log))
                return what, left.copy(flash.path + 'whole')
            if p12(left) not in whole:
                halves += 1
                self.assertEqual(left.message(), '', what)
            end, path = self.machine().settle(left)
            self.assertIn(end, ends, (what, path))
            self.assertLessEqual(len(path), 10, (what, path))
            if end != 'rescue':
                self.assertIn(p12(left), whole, what)
        self.fail('the command was never run')

    def writes(self, run):
        """What a run wrote to the partitions and the store, short."""
        out = []
        for line in run.log:
            line = re.sub(r' bs=1048576| bs=32 count=1| count=1| conv=\S+|/store/techo5/|/dev/mmcblk0', '', line)
            line = re.sub(r'of=p8 bs=512 seek=(\d+)', r'misc \1', line).replace('of=p8', 'misc 0')
            out.append(line)
        return out


class UpdateBoot(Writers):
    @classmethod
    def setUpClass(cls):
        cls.tool = tool('update-boot')

    def command(self, new=NEW):
        path = os.path.join(self.tmp, 'image')
        sim.write(path, new)
        return self.tool.flash_command(path)

    def store(self, new=NEW, **more):
        return dict({'linux.img': OLD, 'linux-next.img': new}, **more)

    def test_the_power_goes_while_it_writes(self):
        for kernel in (b'OK new', b'HANG', b'NOWIFI'):
            with self.subTest(kernel=kernel):
                new = sim.image(kernel)
                f = self.unit(store=self.store(new, **{'linux-prev.img': sim.image(b'OK older')}))
                run, left = self.cut_command(f, self.command(new), (OLD, new), ('up',))
                self.assertEqual(run.outcome, 'ended')
                self.assertIn(', on trial', run.said)
                self.assertEqual((left.message(), p12(left)), ('boot-recovery', new))
                # And with nothing cut: the new one if it comes up, and the old one if it does not.
                path = self.settle(left, 'up', 8)
                self.assertEqual(p12(left), new if kernel == b'OK new' else OLD, path)
                self.assertIsNone(left.store('boot-trial'))
                self.assertEqual(left.store('boot-trial.failed') is None, kernel == b'OK new')

    def test_the_order_of_its_writes(self):
        f = self.unit(store=self.store())
        run = self.machine().run(f, 'init', command=self.command())
        self.assertEqual(self.writes(run), [
            'cp -f linux.img linux-prev.img.new', 'sync', 'mv -f linux-prev.img.new linux-prev.img', 'sync',
            'mv -f boot-trial.new boot-trial', 'sync', 'dd misc 15 [TECHO5-RETURN 0 on trial]', 'sync',
            'dd if=/dev/zero misc 0 []', 'sync', 'dd if=linux-next.img of=p12', 'sync',
            'dd misc 0 [boot-recovery]', 'sync', 'rm -f /run/techo5/rescue-now linux-prev.img.new'])

    def test_without_the_rescue_system_it_is_as_before(self):
        for kw in (NONE, {'p11': FIREOS}, {'fixed': False}):
            with self.subTest(kw=list(kw)):
                f = self.unit(store=self.store(), **kw)
                run = self.machine().run(f, 'init', command=self.command())
                self.assertEqual(self.writes(run), ['cp -f linux.img linux-prev.img', 'dd if=linux-next.img of=p12', 'sync'])
                self.assertRegex(run.said, r'flashed [0-9a-f]{32}\n')
                self.assertEqual((f.message(), p12(f), f.store('boot-trial')), ('boot-recovery', NEW, None))
        # The power cut there: as before too, back in Reverbox, unless it went in the middle of p12, which nothing on
        # such a unit can mend. Its next start is Fire OS's.
        f = self.unit(store=self.store(), **NONE)
        for what, left in self.machine().command_cuts(f, self.command(), self.pool):
            if isinstance(what, str):
                end, path = self.machine().settle(left)
                self.assertEqual((end, left.message()), ('fireos', '') if 'torn write 2' in what else ('up', 'boot-recovery'), what)

    def test_the_flash_does_not_keep_it(self):
        f = self.unit(store=self.store())
        run, left = self.cut_command(f, SPOILED % '*linux-next.img*' + self.command(), (OLD, NEW), ('up',))
        self.assertIn('previous image restored', run.said)
        self.assertEqual((left.message(), p12(left), left.store('boot-trial')), ('boot-recovery', OLD, None))
        self.settle(left, 'up', 1)

    def test_the_flash_keeps_nothing_at_all(self):
        f = self.unit(store=self.store())
        run = self.machine().run(f, 'init', command=SPOILED % '*of=/dev/mmcblk0p12*' + self.command())
        self.assertIn('the next start is the rescue system', run.said)
        self.assertEqual(f.message(), '')
        # The rescue system has the good image, and a flash that works by then.
        self.settle(f, 'up', 7)
        self.assertEqual(p12(f), OLD)

    def test_nothing_is_touched_without_a_way_back(self):
        store = self.store()
        del store['linux.img']
        for kw in ({}, NONE):
            f = self.unit(store=store, **kw)
            run = self.machine().run(f, 'init', command=self.command())
            self.assertNotIn('flashed', run.said)
            self.assertEqual((f.message(), p12(f), f.store('boot-trial')), ('boot-recovery', OLD, None))

    def test_a_health_report_does_not_come_in_between(self):
        fn = re.search(r'^rescue_healthy\(\) \{.*?^\}$', source('rootfs', 'etc', 'techo5', 'boot.sh'), re.S | re.M).group(0)
        f = self.unit(store=self.store(), message=b'', tries='TECHO5-TRIES 1')
        report = ('BB=/bin/busybox.static BOOT_TRIAL= S=/store/techo5 MISC=/dev/mmcblk0p8\n%s\ndd() { /bin/dd "$@"; '
                  'case "$*" in *linux-next.img*of=/dev/mmcblk0p12*) rescue_healthy; /bin/reboot ;; esac; }\n' % fn)
        self.assertEqual(self.machine().run(f, 'init', command=report + self.command()).outcome, 'reboot')
        self.assertEqual((f.message(), p12(f)), ('', NEW))
        self.assertIsNotNone(f.store('boot-trial'))

    def test_counter_check_the_message_not_cleared(self):
        command = self.command()
        without = re.sub(r'^(dd if=/dev/zero of=\$MISC|\[ -z "\$\(dd if=\$MISC) .*\n', '', command, flags=re.M)
        self.assertEqual(command.count('\n') - without.count('\n'), 2)
        with self.assertRaisesRegex(AssertionError, "'boot-recovery' != ''.*\n(.*\n)*.*torn write"):
            self.cut_command(self.unit(store=self.store()), without, (OLD, NEW), ('up',))

    def test_counter_check_not_put_on_trial(self):
        bad = sim.image(b'NOWIFI')
        without = self.command(bad).replace('mv -f $S/boot-trial.new $S/boot-trial\n', '')
        f = self.unit(store=self.store(bad))
        self.assertIn('on trial', self.machine().run(f, 'init', command=without).said)
        self.settle(f, 'rescue', 12)


class ToTwrp(Writers):
    TO = '/usr/local/sbin/to-twrp --yes'

    def test_the_power_goes_while_it_writes(self):
        f = self.unit(store={'linux.img': OLD, 'twrp.img': TWRP, 'boot-trial': 'x\n', 'linux-prev.img': OLD})
        run, left = self.cut_command(f, self.TO, (OLD, TWRP), ('up', 'twrp', 'rescue'))
        self.assertEqual(run.outcome, 'reboot')
        self.assertEqual((left.message(), p12(left), left.store('boot-trial')), ('boot-recovery', TWRP, None))
        # Off and on in TWRP: the rescue system goes back to it, and stays after four times.
        self.assertEqual([self.machine().settle(left)[0] for _ in range(6)], ['twrp'] * 5 + ['rescue'])

    def test_the_flash_does_not_keep_it(self):
        for spoiled, message, said in (('*twrp.img*', 'boot-recovery', 'Linux was put back'),
                                       ('*of=/dev/mmcblk0p12*', '', 'the next start is the rescue system')):
            f = self.unit(store={'linux.img': OLD, 'twrp.img': TWRP})
            script = source('rootfs', 'usr', 'local', 'sbin', 'to-twrp').replace('"$1" != --yes', '1 = 0')
            run = self.machine().run(f, 'init', command=SPOILED % spoiled + script)
            self.assertIn(said, run.said)
            self.assertEqual((f.message(), p12(f) == OLD), (message, bool(message)))

    def test_without_the_rescue_system_it_is_as_before(self):
        f = self.unit(store={'linux.img': OLD, 'twrp.img': TWRP}, **NONE)
        run = self.machine().run(f, 'init', command=self.TO)
        self.assertEqual(self.writes(run), ['dd if=twrp.img of=p12', 'sync', 'dd misc 0 [boot-recovery]',
                                            'dd misc 14 [TECHO5-TRIES 0 to twrp]', 'sync'])
        self.settle(f, 'twrp', 1)


class BackToLinux(Writers):
    def command(self):
        """back-to-linux.sh as TWRP runs it, with TWRP's names for the partitions and the store put right for here."""
        return source('back-to-linux.sh').replace('/cache', '/store').replace('/dev/block/mmcblk', '/dev/mmcblk')

    def test_the_power_goes_while_it_writes(self):
        # TWRP itself may have asked for recovery again.
        for message in (b'', b'boot-recovery'):
            with self.subTest(message=message):
                f = self.unit(p12=TWRP, message=message, store={'linux.img': OLD, 'twrp.img': TWRP})
                run, left = self.cut_command(f, self.command(), (OLD, TWRP), ('up', 'twrp', 'rescue'))
                self.assertEqual(run.outcome, 'reboot')
                self.assertEqual((left.message(), p12(left)), ('boot-recovery', OLD))
                self.settle(left, 'up', 1)

    def test_the_flash_does_not_keep_it(self):
        f = self.unit(p12=TWRP, store={'linux.img': OLD})
        run = self.machine().run(f, 'init', command=SPOILED % '*linux.img*' + self.command())
        self.assertIn('not rebooting', run.said)
        self.assertEqual(f.message(), '')

    def test_without_the_rescue_system_it_is_as_before(self):
        f = self.unit(p12=TWRP, store={'linux.img': OLD}, **NONE)
        run = self.machine().run(f, 'init', command=self.command())
        self.assertEqual(self.writes(run), ['dd if=linux.img of=p12', 'sync'])
        self.assertEqual(run.outcome, 'reboot')


class InstallAgain(Writers):
    """What install.py does to p12 and the message on a unit in TWRP."""
    @classmethod
    def setUpClass(cls):
        cls.tool = tool('install')

    def command(self):
        where = '/dev/mmcblk0p8', '/dev/mmcblk0p11', '/store/techo5'
        return '\n'.join(('said=$(%s); echo "$said"' % self.tool.rescue_clear(*where),
                          'dd if=/store/techo5/linux.img of=/dev/mmcblk0p12 bs=1048576 2>/dev/null; sync',
                          '[ -z "$said" ] || { %s; }' % self.tool.rescue_ask('/dev/mmcblk0p8')))

    def test_the_power_goes_while_it_writes(self):
        f = self.unit(p12=TWRP, store={'linux.img': NEW, 'linux-prev.img': OLD, 'boot-trial': 'x\n'})
        run, left = self.cut_command(f, self.command(), (NEW, TWRP), ('up', 'twrp', 'rescue'))
        self.assertIn('rescue system\nboot-recovery', run.said)
        self.assertEqual((left.message(), left.block(15), p12(left), left.store('boot-trial')),
                         ('boot-recovery', 'TECHO5-RETURN 0 installed', NEW, None))
        self.settle(left, 'up', 1)

    def test_without_the_rescue_system_it_is_as_before(self):
        for kw in (NONE, {'p11': FIREOS}, {'fixed': False}):
            f = self.unit(p12=TWRP, store={'linux.img': NEW}, **kw)
            run = self.machine().run(f, 'init', command=self.command())
            self.assertEqual(self.writes(run), ['dd if=linux.img of=p12', 'sync'])


class InstallRescue(Writers):
    """install-rescue.py's writes, on a unit that is up. Until the last of arm, and from the first of a new write or of
    remove on, the unit does not count on p11, so whatever half of an image is there does no harm."""
    BEFORE, RESCUE = FIREOS, sim.image(b'RESCUE', sim.MARK)

    @classmethod
    def setUpClass(cls):
        cls.tool = tool('install-rescue')

    def command(self, f, steps, **feed):
        """The steps one after the other, as the program runs them, each fed from a file."""
        lines = []
        for _, command, fed in steps:
            if fed:
                sim.write(os.path.join(f.path, 'fs15', fed), feed[fed])
            lines.append('( %s\n) < %s || exit 1' % (command, '/store/' + fed if fed else '/dev/null'))
        return '\n'.join(lines)

    def p11(self, f):
        with open(os.path.join(f.path, 'p11'), 'rb') as p:
            return p.read()

    def flash_command(self, f, new):
        def sha(data):
            return hashlib.sha256(data).hexdigest()
        return self.command(f, self.tool.flash_steps(len(new), sha(new), sha(self.p11(f))), image=new)

    def cut_install(self, f, command, whole):
        """Cuts the power everywhere: Reverbox always comes up, and only counts on a p11 that is whole."""
        halves = 0
        for what, left in self.machine().command_cuts(f, command, self.pool):
            if not isinstance(what, str):
                self.assertEqual(halves > 0, any('of=/dev/mmcblk0p11' in line for line in what.log))
                self.assertEqual(p12(left), OLD)
                self.n += 1
                return what, left.copy(os.path.join(self.tmp, 'whole%d' % self.n))
            if self.p11(left) not in whole:
                halves += 1
                self.assertEqual((left.store('rescue-fixed'), left.message()), (None, 'boot-recovery'), what)
            self.settle(left, 'up', 2)
        self.fail('the command was never run')

    def test_from_nothing_to_armed_and_back(self):
        f = self.unit(p11=self.BEFORE, fixed=False)
        run, f = self.cut_install(f, self.flash_command(f, self.RESCUE), (self.BEFORE, self.RESCUE))
        self.assertEqual((self.p11(f), f.store('rescue-fixed'), f.store('boot_b-next.img')), (self.RESCUE, None, None))
        self.assertIn('p11 holds', run.said)
        self.settle(f, 'up', 1)
        # No mark yet: not armed.
        def arm(f):
            return self.command(f, self.tool.arm_steps(), password='made up\n', script='#!/bin/sh\n')
        run = self.machine().run(f, 'init', command=arm(f))
        self.assertIn('has not left its mark', run.said)
        self.assertIsNone(f.store('rescue-fixed'))
        # Started once, with the message cleared: the rescue system runs, leaves its mark and goes back by itself.
        with open(os.path.join(f.path, 'p8'), 'r+b') as misc:
            misc.write(bytes(32))
        self.assertEqual(self.settle(f, 'up', 2), ['reboot', 'up'])
        run, f = self.cut_install(f, arm(f), (self.RESCUE,))
        self.assertEqual(f.store('rescue-fixed'), self.RESCUE[576:608].hex() + '\n')
        self.settle(f, 'up', 1)
        self.assertEqual(f.block(15), 'TECHO5-RETURN 0 healthy')
        # Another image over it, and then all of it away again.
        other = sim.image(b'RESCUE 2', sim.MARK)
        run, g = self.cut_install(f, self.flash_command(f, other), (self.RESCUE, other))
        self.assertEqual((self.p11(g), g.store('rescue-fixed')), (other, None))
        self.assertIn('has not left its mark', self.machine().run(g, 'init', command=arm(g)).said)
        gone = self.flash_command(f, self.BEFORE) + '\n' + self.command(f, self.tool.cleanup_steps())
        run, f = self.cut_install(f, gone, (self.RESCUE, self.BEFORE))
        self.assertEqual((self.p11(f), f.store('rescue-fixed'), f.store('rescue-wifi.conf')), (self.BEFORE, None, None))
        self.settle(f, 'up', 1)

    def start_by_hand(self, f):
        with open(os.path.join(f.path, 'p8'), 'r+b') as misc:
            misc.write(bytes(32))
        return self.machine().settle(f)

    def arm(self, f):
        return self.machine().run(f, 'init', command=self.command(f, self.tool.arm_steps(), password='made up\n', script='#!/bin/sh\n'))

    def test_the_same_image_written_again_has_to_start_again(self):
        f = self.unit(p11=self.BEFORE, fixed=False)
        for _ in range(2):
            self.machine().run(f, 'init', command=self.flash_command(f, self.tool.tagged(self.RESCUE)))
            self.assertIn('has not left its mark', self.arm(f).said)
            self.assertIsNone(f.store('rescue-fixed'))
            self.assertEqual(self.start_by_hand(f), ('up', ['reboot', 'up']))
            self.arm(f)
            self.assertIsNotNone(f.store('rescue-fixed'))
            self.machine().run(f, 'init', command=self.flash_command(f, self.BEFORE) + '\n' + self.command(f, self.tool.cleanup_steps()))
            self.assertEqual((self.p11(f), f.store('rescue-fixed')), (self.BEFORE, None))

    def test_a_start_that_did_not_come_back_by_itself_is_not_enough(self):
        f = self.unit(p11=self.RESCUE, fixed=False)
        f.put_block(384, 'TECHO5-RESCUE 00 image %s started: %s' % (self.RESCUE[576:608].hex(), sim.LINUX_KERNELS['6.1']))
        f.put_block(390, 'TECHO5-RESCUE 06 back to p12 from image %s (TECHO5-RETURN 1)' % ('ab' * 32))
        self.assertIn('has not left its mark', self.arm(f).said)
        self.assertIsNone(f.store('rescue-fixed'))

    def test_it_can_be_started_by_hand_any_number_of_times(self):
        f = self.unit(p11=self.RESCUE, fixed=False)
        for _ in range(7):
            self.assertEqual(self.start_by_hand(f), ('up', ['reboot', 'up']))
        self.assertEqual(f.block(15), 'TECHO5-RETURN 0 healthy')

    def test_another_unit_at_the_address(self):
        for serial, written in ((sim.SERIAL, True), ('G0SIM00000000002', False)):
            f = self.unit(p11=self.BEFORE)
            before = f.digest()
            steps = self.tool.on_unit(serial, self.tool.flash_steps(len(self.RESCUE), hashlib.sha256(self.RESCUE).hexdigest(),
                                                                    hashlib.sha256(self.BEFORE).hexdigest()))
            for step in steps:
                run = self.machine().run(f, 'init', command=self.command(f, [step], image=self.RESCUE))
                self.assertEqual('another unit answers' in run.said, not written, run.said)
                if not written:
                    self.assertEqual(run.writes, 0)
            os.remove(os.path.join(f.path, 'fs15', 'image'))
            self.assertEqual((self.p11(f) == self.RESCUE, f.digest() == before), (written, not written))

    def test_the_unit_is_known_on_either_kernel(self):
        # On Linux 6.1 the serial number is in the device tree, on 3.18 in /proc/idme, and in the unit here nowhere else.
        for linux in sim.LINUX_KERNELS:
            with self.subTest(linux):
                f = self.unit(p11=self.BEFORE)
                steps = self.tool.on_unit(sim.SERIAL, self.tool.flash_steps(
                    len(self.RESCUE), hashlib.sha256(self.RESCUE).hexdigest(), hashlib.sha256(self.BEFORE).hexdigest()))
                run = self.machine(linux=linux).run(f, 'init', command=self.command(f, steps, image=self.RESCUE))
                self.assertNotIn('another unit answers', run.said)
                self.assertEqual(self.p11(f), self.RESCUE, run.said)

    def test_what_the_write_itself_refuses(self):
        for kw, spoil, why in (({}, 'rm -f /store/techo5/rescue-fixed', 'still counts on p11'),
                               ({'message': b''}, None, 'does not ask for p12'),
                               ({}, 'cat > /store/techo5/boot_b-next.img', 'did not arrive whole'),
                               ({}, 'cat /dev/mmcblk0p11 >', 'copy of p11 on the unit is not right')):
            with self.subTest(why):
                f = self.unit(p11=self.BEFORE, **kw)
                command = self.flash_command(f, self.RESCUE)
                if spoil:
                    self.assertIn(spoil, command)
                    command = command.replace(' && [ ! -e /store/techo5/rescue-fixed ]', '').replace(spoil, spoil.replace(
                        'rm -f', ': ').replace('cat >', 'head -c 100 >').replace('cat /dev', 'head -c 100 /dev'))
                run = self.machine().run(f, 'init', command=command)
                self.assertIn(why, run.said)
                self.assertEqual(self.p11(f), self.BEFORE)

    def test_the_flash_does_not_keep_it(self):
        spoiled = SPOILED.replace('p12', 'p11')
        for which, said, kept in (('*next.img*', 'what was there before is back', True), ('*of=/dev/mmcblk0p11*', 'could not be put back', False)):
            f = self.unit(p11=self.BEFORE, fixed=False)
            run = self.machine().run(f, 'init', command=spoiled % which + self.flash_command(f, self.RESCUE))
            self.assertIn(said, run.said)
            self.assertEqual((self.p11(f) == self.BEFORE, f.store('rescue-fixed')), (kept, None))
            self.assertIsNotNone(f.store('boot_b-prev.img'))
            self.settle(f, 'up', 1)


class InstallerSetsUpRescue(Writers):
    """The rescue system set up by install.py itself: what it writes in TWRP, and the test start the unit then makes
    by itself (rootfs/etc/techo5/boot.sh, rescue_probe). Wherever the power goes, the unit starts something, and it
    counts on boot_b only once that image has started on it and come back."""
    OLD_RESCUE, NEW_RESCUE = sim.image(b'RESCUE', sim.MARK), sim.image(b'RESCUE new', sim.MARK)
    PATHS = {'misc': '/dev/mmcblk0p8', 'p11': '/dev/mmcblk0p11', 'store': '/store/techo5'}

    @classmethod
    def setUpClass(cls):
        cls.tool = tool('install')
        cls.rescue = cls.tool.install_rescue

    def twrp(self, **kw):
        """A unit in TWRP before its first install: Fire OS in boot_b, the message empty."""
        kw = dict({'p11': FIREOS, 'p12': TWRP, 'fixed': False, 'message': b'', 'store': {'linux.img': NEW}}, **kw)
        return self.flash(**kw)

    def armed_twrp(self, **kw):
        """A unit in TWRP that has the rescue system, and counts on it."""
        return self.twrp(**dict({'p11': self.OLD_RESCUE, 'fixed': True}, **kw))

    def image_id(self, image):
        return image[576:608].hex()

    def p11(self, f):
        with open(os.path.join(f.path, 'p11'), 'rb') as p:
            return p.read()

    def p12_steps(self):
        """Step 5 of the installer, and the message again where the unit counted on the rescue system."""
        where = '/dev/mmcblk0p8', '/dev/mmcblk0p11', '/store/techo5'
        return '\n'.join(('said=$(%s); echo "$said"' % self.tool.rescue_clear(*where),
                          'dd if=/store/techo5/linux.img of=/dev/mmcblk0p12 bs=1048576 2>/dev/null; sync',
                          self.tool.rescue_hold(*where),
                          '[ -z "$said" ] || { %s; }' % self.tool.rescue_ask('/dev/mmcblk0p8')))

    def rescue_command(self, f, image, reorder=None):
        """What the installer runs for the rescue system after slot a, each step fed as it is over adb."""
        steps, feed = self.tool.rescue_steps(len(image), hashlib.sha256(image).hexdigest(),
                                             hashlib.sha256(self.p11(f)).hexdigest(), self.image_id(image), **self.PATHS)
        feed.update(image=image, password=b'made-up-password\n')
        lines = []
        for _, command, fed in steps:
            if fed:
                sim.write(os.path.join(f.path, 'fs15', fed), feed[fed])
            lines.append('( %s\n) < %s || exit 1' % (command, '/store/' + fed if fed else '/dev/null'))
        lines.append("printf 'TECHO5-TRIES 0 installed\\n' | dd of=/dev/mmcblk0p8 bs=512 seek=14 count=1 2>/dev/null; sync")
        return '\n'.join(lines)

    def install(self, f, image):
        """The installer's writes, whole. Returns f as it then is."""
        command = self.p12_steps() + '\n' + self.rescue_command(f, image)
        run = self.machine().run(f, 'init', command=command)
        self.assertIn('p11 holds', run.said)
        self.assertEqual((f.message(), p12(f), self.p11(f)), ('boot-recovery', NEW, image))
        self.assertEqual(f.store('rescue-probe'), 'pending %s\n' % self.image_id(image))
        self.assertIsNone(f.store('rescue-fixed'))
        return f

    def assert_counts_on_it_only_when_it_ran(self, f, image, what=''):
        fixed = f.store('rescue-fixed')
        if fixed is None:
            return
        self.assertEqual(self.p11(f), image, what)
        self.assertEqual(fixed, self.image_id(image) + '\n', what)
        crumbs = [f.block(n) for n in range(384, 416)]
        self.assertIn('TECHO5-RESCUE 00 image %s started' % self.image_id(image), crumbs[0], what)
        self.assertTrue(any('back to p12 from image %s ' % self.image_id(image) in c for c in crumbs), what)

    def test_from_twrp_to_armed(self):
        image = self.rescue.tagged(self.NEW_RESCUE)
        f = self.install(self.twrp(), image)
        # Reverbox from p12, the test restart, the rescue system going back, Reverbox again.
        self.assertEqual(self.settle(f, 'up', 3), ['reboot', 'reboot', 'up'])
        self.assert_counts_on_it_only_when_it_ran(f, image)
        self.assertIsNotNone(f.store('rescue-fixed'))
        self.assertIsNone(f.store('rescue-probe'))
        self.assertEqual((f.message(), f.block(15)), ('boot-recovery', 'TECHO5-RETURN 0 healthy'))
        # And the next start is an ordinary one.
        self.assertEqual(sim.Machine(self.tmp).settle(f), ('up', ['up']))

    def test_the_power_goes_while_the_installer_writes(self):
        image = self.rescue.tagged(self.NEW_RESCUE)
        f = self.twrp()
        self.machine().run(f, 'init', command=self.p12_steps())
        halves = 0
        for what, left in self.machine().command_cuts(f, self.rescue_command(f, image), self.pool):
            if not isinstance(what, str):
                self.assertIn('p11 holds', what.said)
                continue
            halves += self.p11(left) not in (FIREOS, image)
            # Only before the first write is the message still empty, as TWRP had it: then Fire OS, still whole there.
            wants = ('fireos',) if left.message() == '' else ('up',)
            if wants == ('fireos',):
                self.assertEqual(self.p11(left), FIREOS, what)
                self.assertRegex(what, '^(before|after) write 1:|^before write 2:')
            copy = left.copy(left.path + 'again')
            end, path = sim.Machine(self.tmp).settle(left)
            self.assertIn(end, wants, (what, path))
            self.assertLessEqual(len(path), 5, (what, path))
            sim.Machine(self.tmp).settle(copy)
            self.assert_counts_on_it_only_when_it_ran(copy, image, what)
        self.assertGreater(halves, 0, 'the power never went while p11 was written')

    def test_the_power_goes_while_the_unit_tests_it(self):
        image = self.rescue.tagged(self.NEW_RESCUE)
        f = self.install(self.twrp(), image)
        m = self.machine()
        states = 0
        for what, end, path, left in m.cuts(f, self.pool, self.tmp, STEP):
            states += 1
            self.assertEqual(end, 'up', (what, path))
            self.assertLessEqual(len(path), 5, (what, path))
            sim.Machine(self.tmp).settle(left)
            self.assert_counts_on_it_only_when_it_ran(left, image, what)
            # One test per image: what is not counted on by now never will be by itself.
            self.assertTrue(left.store('rescue-fixed') or left.store('rescue-probe').startswith('failed '), what)
        self.assertGreater(states, 10 // STEP)

    def test_the_test_start_shows_itself_on_usb(self):
        image = self.rescue.tagged(self.NEW_RESCUE)
        for usb, waits in (('gadget', True), ('looked', False)):
            with self.subTest(usb):
                f = self.install(self.twrp(), image)
                m = self.machine(usb=usb)
                self.assertEqual(m.power_on(f)[0], 'reboot')  # healthy in p12, so into boot_b
                end, runs = m.power_on(f)
                self.assertEqual(end, 'reboot')
                self.assertEqual(runs[-1].clock >= 30, waits, runs[-1].clock)
                # What the installer asks there, on the unit as it then is.
                said = sim.Machine(self.tmp).run(f.copy(f.path + usb), 'init', command=self.tool.TEST_QUERY).said
                kv = dict(re.findall(r'^(\w+)=(.*)$', said, re.M))
                self.assertIn(self.image_id(image), kv['mark'], said)
                self.assertEqual(kv['message'], 'boot-recovery', said)
                self.assertEqual(m.power_on(f)[0], 'up')
                self.assertEqual(f.store('rescue-fixed'), self.image_id(image) + '\n')

    def test_the_test_waits_for_the_first_setup(self):
        # A gift install: the marker of the first setup still to do (echod takes it away when that is done).
        image = self.rescue.tagged(self.NEW_RESCUE)
        f = self.install(self.twrp(), image)
        marker = os.path.join(f.path, 'fs16', 'misc', 'echolocal', 'firstrun')
        sim.write(marker, b'')
        for _ in range(2):
            self.assertEqual(sim.Machine(self.tmp).power_on(f)[0], 'up')  # no restart, and boot_b is not started
            self.assertEqual((f.store('rescue-probe'), f.message()),
                             ('pending %s\n' % self.image_id(image), 'boot-recovery'))
        os.remove(marker)
        self.assertEqual(self.settle(f, 'up', 3), ['reboot', 'reboot', 'up'])
        self.assertEqual(f.store('rescue-fixed'), self.image_id(image) + '\n')

    def test_a_cut_after_p12_is_written_over_a_rescue_never_counted_on(self):
        # boot_b holds a rescue system that does not start and was never counted on, and the message is empty. Once
        # p12 is whole again, a power cut goes there.
        broken = self.rescue.tagged(sim.image(b'HANG', sim.MARK))
        hold = self.tool.rescue_hold('/dev/mmcblk0p8', '/dev/mmcblk0p11', '/store/techo5')
        for steps, ends in ((self.p12_steps(), 'up'), (self.p12_steps().replace(hold, ':'), 'hang')):
            with self.subTest(ends):
                f = self.twrp(p11=broken)
                self.machine().run(f, 'init', command=steps)
                self.assertEqual(sim.Machine(self.tmp).power_on(f)[0], ends)

    def test_only_the_test_start_waits_on_usb(self):
        f = self.unit(message=b'')  # no message, so the loader starts boot_b
        end, runs = self.machine(usb='gadget').power_on(f)
        self.assertEqual(end, 'reboot')
        self.assertLess(runs[-1].clock, 30)

    def not_starting(self, kernel=b'HANG', **machine):
        image = self.rescue.tagged(sim.image(kernel, sim.MARK))
        return image, self.install(self.twrp(), image)

    def test_an_image_that_does_not_start(self):
        for kernel, shows in ((b'HANG', 'hang'), (b'PANIC', 'panic')):
            with self.subTest(kernel=kernel):
                image, f = self.not_starting(kernel)
                m = self.machine()
                self.assertEqual(m.power_on(f)[0], 'reboot')
                self.assertEqual(m.power_on(f)[0], shows)
                # The plug pulled, volume up held: Reverbox.
                self.assertEqual(m.power_on(f, vol_up=True)[0], 'up')
                self.assertEqual(f.store('rescue-probe'), 'failed %s\n' % self.image_id(image))
                self.assertIsNone(f.store('rescue-fixed'))
                # No second try, and every start from here on is Reverbox by itself.
                for _ in range(2):
                    self.assertEqual(m.power_on(f)[0], 'up')

    def owner(self, f, what):
        """Starts f until it is up and stays so, as its owner would: a unit that stays dark has the plug pulled and is
        started again with volume up held. Returns how often that was needed."""
        m, dark, up = sim.Machine(self.tmp), 0, 0
        for _ in range(12):
            end = m.power_on(f)[0]
            if end in ('hang', 'panic'):
                dark += 1
                end = m.power_on(f, vol_up=True)[0]
            up = up + 1 if end == 'up' else 0
            if up == 2:
                return dark
        self.fail('the unit does not come up: %s' % (what,))

    def test_an_image_that_does_not_start_and_the_power_goes(self):
        image, f = self.not_starting()
        for what, end, path, left in self.machine().cuts(f, self.pool, self.tmp, STEP):
            # One test start: at most that, and the start the cut itself sent there, leave the unit dark.
            self.assertLessEqual(self.owner(left, what), 2, (what, path))
            self.assertIsNone(left.store('rescue-fixed'), what)
            self.assertTrue(left.store('rescue-probe').startswith('failed '), what)

    def test_an_image_that_does_not_come_back(self):
        image = self.rescue.tagged(self.NEW_RESCUE)
        f = self.install(self.twrp(), image)
        m = self.machine(program='dies')
        self.assertEqual(m.power_on(f)[0], 'reboot')
        self.assertEqual(m.power_on(f)[0], 'rescue shell')  # its program dies, both commands of it
        self.assertEqual(self.machine().power_on(f, vol_up=True)[0], 'up')
        self.assertEqual(f.store('rescue-probe'), 'failed %s\n' % self.image_id(image))
        self.assertIsNone(f.store('rescue-fixed'))

    def test_marks_missing_or_of_another_image(self):
        image = self.rescue.tagged(self.NEW_RESCUE)
        mine, other = self.image_id(image), 'ab' * 32
        started, back = 'TECHO5-RESCUE 00 image %s started: 6.1', 'TECHO5-RESCUE 01 back to p12 from image %s (x)'
        for why, state, marks, ends in (
                ('no marks', 'running %s' % mine, (), 'failed %s' % mine),
                ('marks of another image', 'running %s' % mine, (started % other, back % other), 'failed %s' % mine),
                ('started and never came back', 'running %s' % mine, (started % mine,), 'failed %s' % mine),
                ('came back, but another one started since', 'running %s' % mine, (started % other, back % mine), 'failed %s' % mine),
                ('asked for another image', 'pending %s' % other, (), 'failed %s' % other),
                ('running for another image', 'running %s' % other, (started % mine, back % mine), 'failed %s' % other),
                ('nonsense', 'pending', (), 'failed ')):
            with self.subTest(why):
                f = self.unit(p11=image, fixed=False, store={'rescue-probe': state + '\n'})
                for n, mark in enumerate(marks):
                    f.put_block(384 + n, mark)
                self.assertEqual(self.machine().settle(f), ('up', ['up']))
                self.assertEqual(f.store('rescue-probe').rstrip(), ends.rstrip())
                self.assertIsNone(f.store('rescue-fixed'))
        # The same with both marks of this image: counted on.
        f = self.unit(p11=image, fixed=False, store={'rescue-probe': 'running %s\n' % mine})
        f.put_block(384, started % mine)
        f.put_block(385, back % mine)
        self.assertEqual(self.machine().settle(f), ('up', ['up']))
        self.assertEqual((f.store('rescue-fixed'), f.store('rescue-probe')), (mine + '\n', None))

    def test_installing_again_over_one_the_unit_counts_on(self):
        image = self.rescue.tagged(self.NEW_RESCUE)
        f = self.armed_twrp()
        command = self.p12_steps() + '\n' + self.rescue_command(f, image)
        halves = 0
        for what, left in self.machine().command_cuts(f, command, self.pool):
            if not isinstance(what, str):
                self.assertIn('p11 holds', what.said)
                whole = left.copy(os.path.join(self.tmp, 'whole-again'))
                continue
            halves += self.p11(left) not in (self.OLD_RESCUE, image)
            copy = left.copy(left.path + 'again')
            # Before the first write, the old rescue system and the old boot image are both there, and the message empty.
            end, path = sim.Machine(self.tmp).settle(left)
            # Half a boot image in p12 is the old rescue system's to put up with: it stays there with its page.
            self.assertIn(end, ('up', 'twrp', 'rescue'), (what, path))
            self.assertLessEqual(len(path), 10, (what, path))
            sim.Machine(self.tmp).settle(copy)
            if copy.store('rescue-fixed') is not None:
                self.assertIn(self.p11(copy), (self.OLD_RESCUE, image), what)
        self.assertGreater(halves, 0)
        self.assertEqual(self.settle(whole, 'up', 3), ['reboot', 'reboot', 'up'])
        self.assert_counts_on_it_only_when_it_ran(whole, image)
        self.assertIsNotNone(whole.store('rescue-fixed'))

    def test_a_second_run_heals_a_cut_while_the_installer_writes(self):
        # A cut in the middle of p12 leaves the old rescue system holding the unit, one in the middle of p11 a damaged
        # image there. From TWRP, put back into p12 with amonet's fastboot (docs/install.md), the installer runs
        # once more, and the unit ends up where the first run meant to leave it.
        first, second = self.rescue.tagged(self.NEW_RESCUE), self.rescue.tagged(self.NEW_RESCUE)
        f = self.armed_twrp()
        command = self.p12_steps() + '\n' + self.rescue_command(f, first)
        kept, halves, waiting = [], {'p11': 0, 'p12': 0}, 0
        for what, left in self.machine().command_cuts(f, command, self.pool):
            if not isinstance(what, str):
                continue
            halves['p12'] += p12(left) not in (TWRP, NEW)
            halves['p11'] += self.p11(left) not in (self.OLD_RESCUE, first)
            kept.append((what, left.copy(os.path.join(self.tmp, 'kept-%d' % len(kept)))))
        self.assertTrue(all(halves.values()), halves)
        for what, left in kept[::STEP]:
            waiting += sim.Machine(self.tmp).settle(left)[0] == 'rescue'
            sim.write(os.path.join(left.path, 'p12'), TWRP)
            self.machine().run(left, 'init', command=self.p12_steps() + '\n' + self.rescue_command(left, second))
            self.assertEqual((p12(left), self.p11(left)), (NEW, second), what)
            self.assertIsNone(left.store('rescue-fixed'), what)
            self.assertEqual(self.settle(left, 'up', 3), ['reboot', 'reboot', 'up'], what)
            self.assert_counts_on_it_only_when_it_ran(left, second, what)
            self.assertIsNotNone(left.store('rescue-fixed'), what)
        if STEP == 1:
            self.assertGreater(waiting, 0, 'no cut left the unit in its old rescue system')

    def test_keeping_the_one_it_has(self):
        f = self.armed_twrp()
        step = self.tool.password_step()
        sim.write(os.path.join(f.path, 'fs15', 'password'), b'made-up-password\n')
        self.machine().run(f, 'init', command=self.p12_steps() + '\n( %s\n) < /store/password' % step[1])
        self.assertEqual(self.settle(f, 'up', 1), ['up'])
        self.assertEqual((self.p11(f), f.store('rescue-fixed') is not None), (self.OLD_RESCUE, True))

    def test_without_it_nothing_changes(self):
        f = self.twrp()
        self.machine().run(f, 'init', command=self.p12_steps())
        with open(os.path.join(f.path, 'p8'), 'r+b') as misc:
            misc.write(b'boot-recovery')  # adb reboot recovery
        self.assertEqual(self.settle(f, 'up', 1), ['up'])
        self.assertEqual((self.p11(f), f.store('rescue-fixed'), f.store('rescue-probe')), (FIREOS, None, None))

    def test_counter_check_counted_on_before_the_test(self):
        # With the order the other way round, a boot_b that does not start is counted on: after a start of Reverbox
        # that fails, the unit is sent there and nothing sends it back.
        boot = source('rootfs', 'etc', 'techo5', 'boot.sh')
        early = boot.replace('\tpending)\n', '\tpending)\n\t\techo "$id" > $S/rescue-fixed\n')
        self.assertNotEqual(early, boot)
        image, f = self.not_starting()
        m = sim.Machine(self.tmp, scripts={'rootfs/etc/techo5/boot.sh': early})
        self.assertEqual(m.power_on(f)[0], 'reboot')
        self.assertEqual(m.power_on(f)[0], 'hang')
        self.assertEqual(m.power_on(f, vol_up=True)[0], 'up')
        self.assertIsNotNone(f.store('rescue-fixed'))


class FromP12sRescue(Writers):
    """The two commands p12's own rescue environment has, as tools/linux/init makes them."""

    def script(self, name):
        """(without the rescue system, with it)"""
        found = re.findall(r'cat > /sbin/%s <<\'?EOF\'?\n(.*?)\nEOF\n' % name, source('init'), re.S)
        self.assertEqual(len(found), 2, name)
        return ['MISC=/dev/mmcblk0p8 TRIES_BLOCK=14\n' + s for s in found]

    def test_retry_tries_again(self):
        # Handed over, but the restart did not come.
        f = self.unit(message=b'', tries='TECHO5-TRIES 5', returns='TECHO5-RETURN 98 no system in p12')
        before, now = self.script('reverbox-retry')
        self.assertEqual(self.machine().run(f.copy(f.path + 'b'), 'init', command=before).outcome, 'reboot')
        self.settle(sim.Flash(f.path + 'b'), 'rescue', 1)  # where the one for other units ends here
        run, left = self.cut_command(f, now, (OLD,), ('up', 'rescue'))
        self.assertEqual(run.outcome, 'reboot')
        self.settle(left, 'up', 1)

    def test_retry_without_the_rescue_system_is_as_before(self):
        f = self.unit(tries='TECHO5-TRIES 5', **NONE)
        run = self.machine().run(f, 'init', command=self.script('reverbox-retry')[0])
        self.assertEqual(self.writes(run), ['dd misc 14 [TECHO5-TRIES 0 retry]', 'sync'])

    def test_retry_keeps_its_earlier_name_beside_the_new_one(self):
        for name in ('init', 'init-rescue'):
            with self.subTest(name):
                self.assertIn('\nchmod 755 /sbin/reverbox-retry\n$BB ln -sf reverbox-retry /sbin/techo5-retry ', source(name))

    def test_no_way_to_a_fire_os_that_is_not_there(self):
        f = self.unit()
        before = f.digest()
        run = self.machine().run(f, 'init', command=self.script('to-android')[1])
        self.assertEqual((run.outcome, run.writes, f.digest()), ('ended', 0, before))
        self.assertIn('nothing was changed', run.said)


def rootfs(starts=True):
    """A Reverbox root filesystem as far as the model needs one. starts: its daemon comes up."""
    files = {'sbin/init': b'#!/bin/sh\n', 'usr/local/bin/echod': b'', 'etc/inittab': b'',
             'etc/techo5/boot.sh': source('rootfs', 'etc', 'techo5', 'boot.sh').encode(),
             'etc/techo5-release': b'reverbox new\n', 'usr/local/sbin/techo5-rescue-now': b''}
    if starts:
        files['HEALTHY'] = b''
    out = io.BytesIO()
    with tarfile.open(fileobj=out, mode='w:gz') as t:
        for name, data in files.items():
            info = tarfile.TarInfo(name)
            info.size, info.mode = len(data), 0o755
            t.addfile(info, io.BytesIO(data))
    return out.getvalue()


class SwitchFromDot(Writers):
    """The change from TECHO5 Dot to Reverbox over Wi-Fi (reverbox_switch.py), in the program's order, with TECHO5
    Dot's own slotctl, init and boot.sh. After a power cut anywhere, one of the two systems comes up; with an older
    boot image of TECHO5 Dot, after a cut in the first moment of a start only with volume up held, as after any of its
    own restarts (test_an_older_start_has_a_moment_that_needs_volume_up)."""
    DOT, NEW618 = sim.image(b'OK techo5-dot'), sim.image(b'OK new')
    UPLOAD = '/store/techo5/reverbox-update.tar.gz'
    LOADER = b'kaeru\x002.0.0-g7673aa2-dirty\x00'  # the Echo 2nd gen's (tools/linux/init)
    version, release = 'v1.0.119', 'techo5-dot v1.0.119 (220e370)'
    word = 'boot-fastboot'  # what that release's start leaves for the loader; an older one leaves boot-recovery

    @classmethod
    def setUpClass(cls):
        sys.path.insert(0, HERE)
        import reverbox_switch
        cls.program = reverbox_switch
        cls.rescue, cls.kernel = tool('install-rescue'), tool('update-boot')
        cls.RESCUE = cls.rescue.tagged(sim.image(b'RESCUE', sim.MARK))

    def machine(self, **kw):
        return sim.Machine(self.tmp, **dict(dict(linux='3.18', tar=True, dot=self.version), **kw))

    def echo(self, starts=True):
        """An Echo as TECHO5 Dot leaves it, the new system's file already sent to it."""
        f = self.flash(p11=FIREOS, p12=self.DOT, fixed=False, rescue_now=False, expdb=self.LOADER,
                       message=self.word.encode(), tries='TECHO5-TRIES 0 healthy',
                       store={'linux.img': self.DOT, 'reverbox-update.tar.gz': rootfs(starts)})
        sim.write(os.path.join(f.path, 'fs15', 'techo5', 'slots', 'a', 'etc', 'techo5-release'), self.release + '\n')
        return f

    def on(self, f, command, kernel='OK techo5-dot'):
        """command on the unit as it runs, to its end. No power is cut."""
        done = self.machine().run(f, 'init', command=command, kernel=kernel)
        self.assertEqual(done.outcome, 'ended', done.said)
        return done

    def step(self, flash, command, whole, running='OK techo5-dot'):
        """command on the unit as it runs, with the power cut around every write it makes. Returns its whole run and
        the unit after that."""
        machine, after = self.machine(), None
        for what, left in self.machine().command_cuts(flash, command, self.pool, running):
            if not isinstance(what, str):
                self.assertEqual(what.outcome, 'ended', what.said)
                self.n += 1
                after = what, left.copy(os.path.join(self.tmp, 'step%d' % self.n))
                continue
            torn = p12(left) not in whole
            if torn:
                self.assertEqual(left.message(), '', what)  # no start is sent to half an image
            end, path = machine.settle(left)
            self.assertEqual(end, 'up', (what, path))
            self.assertLessEqual(len(path), 10, (what, path))
            self.assertIn(p12(left), whole, (what, path))
        return after

    def restart(self, f, starts=8):
        """The unit starts again, with the power cut around every write of every start, and then without."""
        self.n += 1
        g = f.copy(os.path.join(self.tmp, 'restart%d' % self.n))
        if self.word == 'boot-fastboot':
            self.cut_everywhere(g, ('up',), starts, self.machine())
        else:
            self.older_cuts(g, starts)
        return self.settle(f, 'up', starts, self.machine())

    def older_cuts(self, f, starts):
        """The same for the older start, which leaves boot-recovery: the loader clears that, so a cut before the start
        has written it again sends the next one to p11. Returns the cuts that ended elsewhere than in a system. Each
        of them was in that stretch (its first breadcrumbs, the count of tries, the message itself), and volume up
        leads out."""
        early = r'of=/dev/mmcblk0p8 bs=512 seek=(14|1[789]) '
        stretch = r'^start \d+, (before write \d+: dd (%s|of=/dev/mmcblk0p8 bs=32 )|after write \d+: dd %s)' % (early, early)
        m, elsewhere = self.machine(), []
        for cut, end, path, left in m.cuts(f, self.pool, self.tmp, STEP):
            self.assertLessEqual(len(path), starts, (cut, path))
            if end == 'up':
                continue
            elsewhere.append(cut)
            self.assertEqual(end, 'fireos', (cut, path))
            self.assertRegex(cut, stretch, path)
            self.assertEqual(self.machine().power_on(left, vol_up=True)[0], 'up', cut)
        return elsewhere

    def slot(self, f):
        active = f.store('active').strip()
        return active, f.store('slots', active + '.state').strip(), f.store('slots', active, 'etc', 'techo5-release').strip()

    def command(self, f, steps, **feed):
        return InstallRescue.command(self, f, steps, **feed)

    def rescue_command(self, f):
        """What install-rescue.py's ensure writes: the image into p11, the password and the script, and the wish for
        a test at the next healthy start."""
        def sha(data):
            return hashlib.sha256(data).hexdigest()
        with open(os.path.join(f.path, 'p11'), 'rb') as p:
            was = sha(p.read())
        test = ('test', 'f=%s/%s; cat > $f.new && mv -f $f.new $f && sync' % (self.rescue.S, self.rescue.PROBE_FLAG),
                'probe')
        steps = self.rescue.flash_steps(len(self.RESCUE), sha(self.RESCUE), was) + self.rescue.arm_steps()[:2] + [test]
        return self.command(f, steps, image=self.RESCUE, password='made up\n', script=source('back-to-linux.sh'),
                            probe='pending %s\n' % self.RESCUE[self.rescue.ID].hex())

    def flash_new(self, f, new):
        sim.write(os.path.join(f.path, 'fs15', 'techo5', 'linux-next.img'), new)
        self.n += 1
        path = os.path.join(self.tmp, 'image%d' % self.n)
        sim.write(path, new)
        return self.kernel.flash_command(path)

    def install(self):
        return 'slotctl install %s; rc=$?; rm -f %s; sync; exit $rc' % (self.UPLOAD, self.UPLOAD)

    def walk(self):
        f = self.echo()
        mark = self.program.mark_command(self.release)
        _, f = self.step(f, mark, (self.DOT,))
        self.assertEqual(f.store('reverbox-switch'), self.release + '\n')
        run, f = self.step(f, self.install(), (self.DOT,))
        self.assertRegex(run.said, r'(?m)^slotctl: slot b: reverbox new')
        self.assertEqual(self.slot(f), ('b', 'trial 2', 'reverbox new'))
        self.restart(f)
        self.assertEqual(self.slot(f), ('b', 'good', 'reverbox new'))
        self.assertEqual(f.store('slots', 'a.state').strip(), 'good')  # TECHO5 Dot stays beside it
        # TECHO5 Dot's newer start leaves the other word for the loader, and Rescue Mode is written only with this one.
        self.assertEqual(f.message(), self.word)
        _, f = self.step(f, self.program.ASK_P12, (self.DOT,))
        self.assertEqual(f.message(), 'boot-recovery')
        _, f = self.step(f, self.rescue_command(f), (self.DOT,))
        self.restart(f)
        self.assertEqual(f.store('rescue-fixed'), self.RESCUE[self.rescue.ID].hex() + '\n')
        _, f = self.step(f, self.program.ASK_P12, (self.DOT,))
        run, f = self.step(f, self.flash_new(f, self.NEW618), (self.DOT, self.NEW618))
        self.assertIn(', on trial', run.said)
        self.restart(f)
        self.assertEqual(p12(f), self.NEW618)
        self.assertIsNone(f.store('boot-trial'))
        _, f = self.step(f, 'mv /store/techo5/linux-next.img /store/techo5/linux.img', (self.NEW618,), 'OK new')
        _, f = self.step(f, self.program.UNMARK, (self.NEW618,), 'OK new')
        self.assertIsNone(f.store('reverbox-switch'))
        self.settle(f, 'up', 1, self.machine())
        self.assertEqual(self.slot(f), ('b', 'good', 'reverbox new'))

    def test_the_power_goes_anywhere_on_the_way(self):
        self.walk()

    def test_from_the_oldest_checked_release(self):
        self.version, self.release = 'v1.0.19', 'techo5-dot v1.0.19 (abc1234)'
        self.word = 'boot-recovery'
        self.walk()

    def test_a_new_system_that_does_not_come_up_leaves_techo5_dot(self):
        f = self.echo(starts=False)
        self.on(f, self.install())
        self.restart(f, 10)
        self.assertEqual(self.slot(f), ('a', 'good', self.release))
        self.assertEqual((p12(f), f.store('slots', 'b.state').strip()), (self.DOT, 'bad'))

    def test_an_older_start_has_a_moment_that_needs_volume_up(self):
        # TECHO5 Dot v1.0.19 restarting by itself, with nothing of the change done to it.
        self.version, self.release, self.word = 'v1.0.19', 'techo5-dot v1.0.19 (abc1234)', 'boot-recovery'
        self.assertTrue(self.older_cuts(self.echo(), 8))

    def before_the_kernel(self):
        """The unit with the new system and Rescue Mode, without the cuts on the way there (walk has them)."""
        f = self.echo()
        self.on(f, self.install())
        self.settle(f, 'up', 8, self.machine())
        self.on(f, self.program.ASK_P12)
        self.on(f, self.rescue_command(f))
        self.settle(f, 'up', 8, self.machine())
        self.assertIsNotNone(f.store('rescue-fixed'))
        self.on(f, self.program.ASK_P12)
        return f

    def test_a_new_kernel_that_does_not_start_is_taken_back(self):
        for kernel in (b'HANG', b'PANIC', b'NOWIFI'):
            with self.subTest(kernel=kernel):
                f = self.before_the_kernel()
                new = sim.image(kernel)
                self.on(f, self.flash_new(f, new))
                self.assertEqual(p12(f), new)
                path = self.settle(f, 'up', 12, self.machine())
                self.assertEqual(p12(f), self.DOT, path)

    def test_counter_check_the_other_word_left_in_the_message(self):
        f = self.echo()
        self.assertEqual(f.message(), 'boot-fastboot')
        done = self.machine().run(f, 'init', command=self.rescue_command(f), kernel='OK techo5-dot')
        with open(os.path.join(f.path, 'p11'), 'rb') as p:
            self.assertEqual(p.read(), FIREOS, done.said)

    def test_counter_check_the_kernel_before_rescue_mode(self):
        f, machine = self.echo(), self.machine()
        self.on(f, self.install())
        self.settle(f, 'up', 8, self.machine())
        self.on(f, self.program.ASK_P12)
        ends = [machine.settle(left)[0] for what, left in
                self.machine().command_cuts(f, self.flash_new(f, self.NEW618), self.pool, 'OK techo5-dot')
                if isinstance(what, str)]
        self.assertTrue(any(end != 'up' for end in ends), ends)


if __name__ == '__main__':
    unittest.main()
