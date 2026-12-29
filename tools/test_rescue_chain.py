#!/usr/bin/env python3
"""How an Echo 2nd gen with the rescue system in boot_b starts, whatever goes wrong (docs/rescue.md): the real
init, init-rescue, boot.sh, slotctl and techo5-rescue-now on a modelled unit (tools/rescue_sim.py). However a start
fails, and wherever the power goes, the unit ends up in Reverbox or in the rescue system, after a bounded number of
starts, and never in Fire OS. And a unit without the rescue system writes what it always wrote.

    TECHO5_BUSYBOX=/path/to/busybox.static python3 tools/test_rescue_chain.py

TECHO5_RESCUE_PROGRAM=<techo5-rescue built for this computer> runs that instead of the stand-in for its decide.
TECHO5_SIM_DEEP=<n> also cuts the power again in every state a cut can leave, up to n more times in a row. After five
starts that were all cut short a good unit rightly stays in the rescue system, which is not what these tests expect.
TECHO5_SIM_QUICK=1 cuts it, and lets kernels die and stall, at one place in seven only (and in the middle of every
write to p12). TECHO5_SIM_JOBS is how many starts run at once. tools/rescue_tests.py runs the tests beside each other.
"""
import concurrent.futures
import hashlib
import importlib.util
import os
import re
import shutil
import tarfile
import tempfile
import unittest

import rescue_sim as sim

FIREOS = sim.image(b'FIREOS')
GOOD, BAD = ('a', 'good', True), ('a', 'good', False)
WHY = sim.available()
STEP = 7 if os.environ.get('TECHO5_SIM_QUICK') else 1
DEEP = int(os.environ.get('TECHO5_SIM_DEEP') or 0)


def trial(new, before=b'OK'):
    """The store of a unit with a new boot image on trial, by its sha256, and the last good one kept."""
    return {'boot-trial': hashlib.sha256(sim.image(new)).hexdigest() + '\n', 'linux-prev.img': sim.image(before)}


@unittest.skipIf(WHY, WHY)
class Case(unittest.TestCase):
    def setUp(self):
        # In memory where there is some: the model makes and removes a small folder tree for each start.
        d = tempfile.TemporaryDirectory(dir='/dev/shm' if os.access('/dev/shm', os.W_OK) else None)
        self.addCleanup(d.cleanup)
        self.tmp = d.name
        self.n = 0
        self.pool = concurrent.futures.ThreadPoolExecutor(int(os.environ.get('TECHO5_SIM_JOBS', 0)) or os.cpu_count())
        self.addCleanup(self.pool.shutdown)

    def flash(self, **kw):
        self.n += 1
        kw.setdefault('message', b'boot-recovery')
        return sim.Flash.new(os.path.join(self.tmp, 'flash%d' % self.n), **kw)

    def machine(self, **kw):
        return sim.Machine(self.tmp, **kw)

    def settle(self, flash, want, starts, machine=None):
        """flash ends up as want, after at most this many starts."""
        end, path = (machine or self.machine()).settle(flash)
        self.assertEqual(end, want, path)
        self.assertLessEqual(len(path), starts, path)
        return path

    def cut_everywhere(self, flash, wants, starts, machine=None):
        """The same, with the power cut around every write on the way there."""
        m = machine or self.machine()
        todo, seen, n = [('', flash, DEEP)], {flash.digest()}, 0
        while todo:
            how, f, more = todo.pop(0)
            for cut, end, path, left in m.cuts(f, self.pool, self.tmp if more else None, STEP):
                n += 1
                self.assertIn(end, wants, (how, cut, path))
                self.assertLessEqual(len(path), starts, (how, cut, path))
                if left and left.digest() not in seen:
                    seen.add(left.digest())
                    todo.append((how + cut + '; ', left, more - 1))
                elif left:
                    shutil.rmtree(os.path.dirname(left.path))
            if how:
                shutil.rmtree(os.path.dirname(f.path))
        self.assertGreater(n, 10 // STEP, 'the power was hardly cut at all')
        if DEEP:
            print('%s: %d cuts, %d states' % (self.id().split('.')[-1], n, len(seen)))


class Starts(Case):
    def test_an_ordinary_start(self):
        f = self.flash()
        self.cut_everywhere(f.copy(f.path + 'c'), ('up',), 3)
        self.assertEqual(self.settle(f, 'up', 1), ['up'])
        self.assertEqual((f.message(), f.block(14), f.block(15)),
                         ('boot-recovery', 'TECHO5-TRIES 0 healthy', 'TECHO5-RETURN 0 healthy'))
        self.assertEqual(f.store('rescue-wifi.conf'), 'network={\n}\n')

    def test_a_kernel_that_never_starts(self):
        for kernel in (b'HANG', b'PANIC'):
            with self.subTest(kernel=kernel):
                f = self.flash(p12=sim.image(kernel))
                self.cut_everywhere(f.copy(f.path + 'c'), ('rescue',), 12)
                # Five tries of p12, each brought back by the rescue system but the last.
                self.assertEqual(self.settle(f, 'rescue', 10).count(kernel.decode().lower()), 5)
                self.assertEqual(f.message(), '')
                # And there it stays when it is turned off and on.
                self.settle(f, 'rescue', 1)

    def test_a_kernel_that_dies_on_the_way_wherever_that_is(self):
        for i, end, path, _ in self.at_every_command(b'DIE'):
            if end == 'rescue':
                # Counted from the last start that had reported itself healthy, if one had: they begin anew there.
                healthy = [n for n, p in enumerate(path, 1) if p == 'panic, healthy']
                self.assertLessEqual(len(path) - max(healthy, default=0), 12, (i, path))
            else:
                # Only one that had reported itself healthy, by then or before it died: nothing here ends a row of
                # those (docs/rescue.md). That report comes late in a start.
                self.assertTrue(end == 'up' or 'panic, healthy' in path, (i, end, path))
                self.assertGreater(i, 120, (end, path))

    def at_every_command(self, how, once=False):
        """Settles a unit whose kernel does how at the first command of its start, one at the second, and so on:
        (which, where it settled, how its starts ended, its Flash). once: (which, how one start ended, its Flash)."""
        _, runs = self.machine().power_on(self.flash())
        yield from self.at_commands(how, range(1, sum(r.calls for r in runs), STEP), once)

    def at_commands(self, how, which, once):
        self.machine()  # puts the busybox there that all of them use

        def one(i):
            name = '%s%s%s' % (how.decode(), i, 'once' if once else '')
            f = sim.Flash.new(os.path.join(self.tmp, name), p12=sim.image(b'%s %s' % (how, str(i).encode())), message=b'boot-recovery')
            m = sim.Machine(self.tmp)
            return (i, m.power_on(f)[0], f) if once else (i, *m.settle(f), f)
        yield from self.pool.map(one, which)

    def test_a_start_that_stalls_while_the_kernel_lives_on(self):
        early, guarded, late = [], 0, 0
        # Few commands follow the health report, and which number it has differs a little from start to start. So those
        # after it are counted from it.
        for i, end, f in self.at_commands(b'STALL', ['healthy+%d' % n for n in range(1, 13, STEP)], once=True):
            self.assertEqual((end, f.block(14)), ('stuck', 'TECHO5-TRIES 0 healthy'), i)
            late += 1
        for i, end, f in self.at_every_command(b'STALL', once=True):
            if f.block(14) == 'TECHO5-TRIES 0 healthy':
                # Healthy before it stalled, or never got to stalling: the guard leaves that alone.
                self.assertIn(end, ('stuck', 'up'), i)
            elif end == 'stuck':
                early.append(i)
            else:
                self.assertEqual((end, f.message()), ('guard', ''), i)
                guarded += 1
        self.assertGreater(guarded, 100 // STEP)
        self.assertGreater(late, 3 // STEP)
        # Before init has found the rescue system there is nothing yet that could restart the unit: its first
        # commands, up to the guard's own. A start that stalls in them waits for the plug to be pulled.
        self.assertLess(max(early), 45)
        # And from the guard's restart on it goes the way of every start that failed.
        f = self.flash(p12=sim.image(b'STALL 100'))
        path = self.settle(f, 'rescue', 10)
        self.assertEqual(path.count('guard'), 5, path)

    def test_without_the_guard_it_would_stay_stuck(self):
        with open(os.path.join(sim.LINUX, 'init'), encoding='utf-8') as s:
            init = s.read()
        without = init.replace('start_guard', 'true ')
        self.assertNotEqual(without, init)
        f = self.flash(p12=sim.image(b'STALL 100'))
        self.assertEqual(self.machine(scripts={'init': without}).power_on(f.copy(f.path + 'w'))[0], 'stuck')
        self.assertEqual(self.machine().power_on(f)[0], 'guard')

    def test_a_bad_update_goes_back_to_the_good_slot(self):
        f = self.flash(slots=(GOOD, ('b', 'trial 2', False)), active='b')
        self.cut_everywhere(f.copy(f.path + 'c'), ('up',), 9)
        self.settle(f, 'up', 5)
        self.assertEqual((f.store('slots', 'a.state'), f.store('slots', 'b.state'), f.store('active')),
                         ('good\n', 'bad\n', 'a\n'))
        self.assertEqual(f.block(15), 'TECHO5-RETURN 0 healthy')

    def test_a_good_update_is_kept(self):
        f = self.flash(slots=(GOOD, ('b', 'trial 2', True)), active='b')
        self.cut_everywhere(f.copy(f.path + 'c'), ('up',), 5)
        self.settle(f, 'up', 1)
        self.assertEqual(f.store('slots', 'b.state'), 'good\n')

    def test_active_names_a_slot_without_a_state(self):
        for slots, want in (((GOOD, ('b', '', True)), 'up'), ((('b', '', True),), 'rescue')):
            with self.subTest(want):
                f = self.flash(slots=slots, active='b')
                os.remove(os.path.join(f.path, 'fs15', 'techo5', 'slots', 'b.state'))
                self.settle(f, want, 2)

    def test_no_slot_ever_healthy(self):
        f = self.flash(slots=(BAD, ('b', 'trial 2', False)), active='b')
        self.cut_everywhere(f.copy(f.path + 'c'), ('rescue',), 13)
        self.settle(f, 'rescue', 11)

    def test_a_bad_boot_image_on_trial_is_replaced(self):
        for kernel in (b'HANG', b'PANIC', b'NOWIFI', b'DIE 70'):
            with self.subTest(kernel=kernel):
                f = self.flash(p12=sim.image(kernel), store=trial(kernel))
                self.cut_everywhere(f.copy(f.path + 'c'), ('up',), 12)
                self.settle(f, 'up', 7)
                with open(os.path.join(f.path, 'p12'), 'rb') as p12:
                    self.assertEqual(p12.read(), sim.image(b'OK'))
                self.assertEqual(f.store('boot-trial.failed').split()[0], trial(kernel)['boot-trial'].strip())
                self.assertIsNone(f.store('boot-trial'))

    def test_the_probes_note_brings_the_previous_image_back(self):
        # The Linux 6.18 probe notes itself as on trial again after each healthy start, with no sum
        # (tools/linux/kernel-618-probe/log): should a later start fail, the previous image comes back.
        noted = {'boot-trial': 'probe\n', 'linux-prev.img': sim.image(b'OK')}
        for kernel in (b'HANG', b'PANIC'):
            with self.subTest(kernel=kernel):
                f = self.flash(p12=sim.image(kernel), store=noted)
                self.cut_everywhere(f.copy(f.path + 'c'), ('up',), 12)
                self.settle(f, 'up', 7)
                with open(os.path.join(f.path, 'p12'), 'rb') as p12:
                    self.assertEqual(p12.read(), sim.image(b'OK'))
                self.assertIsNone(f.store('boot-trial'))
        # And the counter-check: without the note the image stays, and the rescue system is where it ends.
        f = self.flash(p12=sim.image(b'HANG'), store={'linux-prev.img': sim.image(b'OK')})
        self.settle(f, 'rescue', 10)
        with open(os.path.join(f.path, 'p12'), 'rb') as p12:
            self.assertEqual(p12.read(), sim.image(b'HANG'))

    def test_a_good_boot_image_on_trial_is_kept(self):
        f = self.flash(store=trial(b'OK', b'HANG'))
        self.cut_everywhere(f.copy(f.path + 'c'), ('up',), 4)
        self.settle(f, 'up', 1)
        self.assertIsNone(f.store('boot-trial'))
        self.assertIsNone(f.store('boot-trial.failed'))

    def test_nothing_to_start_in_p12(self):
        for what, img in (('empty', bytes(4096)), ('garbage', os.urandom(4096))):
            with self.subTest(what):
                f = self.flash(p12=img)
                self.cut_everywhere(f.copy(f.path + 'c'), ('rescue',), 4)
                self.settle(f, 'rescue', 2)

    def test_a_broken_store_or_userdata(self):
        for part, mode, want, starts in ((15, 'broken', 'rescue', 2), (15, 'panic', 'rescue', 22),
                                         (16, 'broken', 'up', 1), (16, 'panic', 'rescue', 14)):
            with self.subTest(part=part, mode=mode):
                f = self.flash(modes={part: mode})
                self.cut_everywhere(f.copy(f.path + 'c'), (want,), starts + 3)
                self.settle(f, want, starts)

    def test_the_rescue_system_counts_alone_without_a_store(self):
        # No store to read the installer's file from: the mark in p11 is enough to arm late.
        f = self.flash(modes={15: 'broken'}, fixed=False)
        self.settle(f, 'rescue', 2)

    def test_the_program_missing_or_dying(self):
        for program in ('missing', 'dies', 'serve dies'):
            with self.subTest(program):
                m = self.machine(program=program)
                f = self.flash(p12=sim.image(b'HANG'))
                self.cut_everywhere(f.copy(f.path + 'c'), ('rescue shell',), 12, m)
                self.settle(f, 'rescue shell', 10, m)

    def test_exit_code_0_is_not_believed_without_the_message(self):
        self.settle(self.flash(message=b''), 'rescue', 1, self.machine(program='lies'))

    def test_the_program_is_restarted_five_times(self):
        f = self.flash(message=b'', returns='TECHO5-RETURN 99 asked for')
        end, runs = self.machine(program='serve dies').power_on(f)
        self.assertEqual(end, 'rescue shell')
        self.assertEqual(runs[0].said.count('starting techo5-rescue'), 5)

    def test_back_from_rescue_once_it_is_mended(self):
        f = self.flash(p12=sim.image(b'HANG'), tries='TECHO5-TRIES 5')
        self.settle(f, 'rescue', 10)
        sim.write(os.path.join(f.path, 'p12'), sim.image(b'OK'))
        # reverbox-retry, from a shell of the rescue system, taken out of the script that makes it.
        with open(os.path.join(sim.LINUX, 'init-rescue'), encoding='utf-8') as s:
            retry = re.search(r'cat > /sbin/reverbox-retry <<EOF\n(.*?)\nEOF\n', s.read(), re.S).group(1)
        env = 'BB=/bin/busybox.static MISC=/dev/mmcblk0p8 RETURN_BLOCK=15 TRIES_BLOCK=14\n'
        self.assertEqual(self.machine().run(f, 'init', command=env + retry).outcome, 'reboot')
        self.assertEqual(self.settle(f, 'up', 1), ['up'])

    def test_a_rescue_that_was_repaired_starts_with_a_clean_try_count(self):
        f = self.flash(message=b'', tries='TECHO5-TRIES 5', returns='TECHO5-RETURN 99 handed over')
        self.settle(f, 'rescue', 1)
        self.assertEqual(f.block(14), 'TECHO5-TRIES 0 rescue')

    def test_the_marker_for_the_initramfs_is_still_honoured(self):
        f = self.flash(store={'rescue': ''})
        self.settle(f, 'p12 rescue', 1)
        self.assertIsNone(f.store('rescue'))

    def test_a_message_the_loader_left_is_cleared(self):
        f = self.flash()
        r = self.machine().run(f, 'init')
        self.assertTrue(r.outcome.startswith('switch'), r.outcome)
        self.assertEqual(f.message(), '')


class NoSystemInP12(Case):
    """p12 finds nothing to boot: it says so (TECHO5-RETURN 98) to a rescue system that may be able to help, or may
    not even start."""

    def test_a_boot_image_on_trial_that_cannot_mount_the_store(self):
        f = self.flash(p12=sim.image(b'NOSTORE'), store=trial(b'NOSTORE'))
        # Cut twice while the rescue system mounts the store, it does without it once: the next test.
        self.cut_everywhere(f.copy(f.path + 'c'), ('up', 'rescue') if DEEP else ('up',), 6)
        self.settle(f, 'up', 3)
        with open(os.path.join(f.path, 'p12'), 'rb') as p12:
            self.assertEqual(p12.read(), sim.image(b'OK'))

    def test_and_the_power_goes_twice_while_the_store_is_mounted(self):
        f = self.flash(p12=sim.image(b'NOSTORE'), store=trial(b'NOSTORE'), message=b'', returns='TECHO5-RETURN 98 no system in p12')
        f.put_block(383, 'TECHO5-MOUNT store 2 userdata 0 wifi 0')
        self.settle(f, 'rescue', 1)
        # Turned off and on, the last good image is put back all the same.
        self.settle(f, 'up', 4)
        with open(os.path.join(f.path, 'p12'), 'rb') as p12:
            self.assertEqual(p12.read(), sim.image(b'OK'))

    def test_no_start_that_was_ever_healthy(self):
        # Not "no system": there is one, and the rescue page says that it did not come up several times.
        f = self.flash(slots=(BAD,), tries='TECHO5-TRIES 5')
        self.assertEqual(self.machine().power_on(f)[0], 'reboot')
        self.assertEqual(f.block(15), 'TECHO5-RETURN 4 not healthy')
        self.cut_everywhere(f.copy(f.path + 'c'), ('rescue',), 3)
        self.settle(f, 'rescue', 1)
        self.assertEqual(f.block(15), 'TECHO5-RETURN 4 rescue')
        self.settle(f, 'rescue', 1)
        # And with a boot image on trial it is that one's fault.
        f = self.flash(slots=(GOOD,), p12=sim.image(b'NOWIFI'), tries='TECHO5-TRIES 5', store=trial(b'NOWIFI'))
        self.settle(f, 'up', 3)

    def test_no_start_that_was_ever_healthy_and_no_rescue_system_either(self):
        for falls_back in (False, True):
            m = self.machine(falls_back=falls_back)
            f = self.flash(p11=sim.image(b'HANG', sim.MARK), slots=(BAD,), tries='TECHO5-TRIES 5')
            ends = [m.power_on(f)[0], m.power_on(f)[0]]
            self.assertEqual(ends, ['reboot', 'fireos' if falls_back else 'hang'])
            self.assertEqual([m.power_on(f, vol_up=True)[0], m.power_on(f)[0]], ['p12 rescue', 'p12 rescue'])

    def test_a_store_that_does_not_mount_at_first(self):
        self.settle(self.flash(modes={15: 'fails 3'}), 'up', 1)

    def test_a_store_that_does_not_mount_for_a_while(self):
        f = self.flash(modes={15: 'fails 12'})
        self.assertEqual(self.settle(f, 'rescue', 2), ['reboot', 'rescue'])
        self.assertEqual(f.block(15).split()[:2], ['TECHO5-RETURN', '0'])
        self.settle(f, 'up', 2)  # off and on again

    def test_a_dirty_store_is_mended(self):
        f = self.flash(modes={15: 'dirty'})
        self.settle(f, 'rescue', 2)
        self.settle(f, 'up', 2)

    def test_a_rescue_system_that_does_not_start(self):
        for falls_back in (False, True):
            with self.subTest(falls_back=falls_back):
                m = self.machine(falls_back=falls_back)
                f = self.flash(p11=sim.image(b'HANG', sim.MARK), slots=())
                ends = [m.power_on(f)[0], m.power_on(f)[0]]
                self.assertEqual(ends, ['reboot', 'fireos' if falls_back else 'hang'])
                # The button leads into p12's own rescue, not back to where nothing starts, and so does every start after.
                self.assertEqual([m.power_on(f, vol_up=True)[0], m.power_on(f)[0]], ['p12 rescue', 'p12 rescue'])
                # And as soon as there is a system again it starts.
                sim.write(os.path.join(f.path, 'fs15', 'techo5', 'slots', 'a', 'sbin', 'init'), '#!/bin/sh\n', 0o755)
                sim.write(os.path.join(f.path, 'fs15', 'techo5', 'slots', 'a', 'HEALTHY'), '')
                sim.write(os.path.join(f.path, 'fs15', 'techo5', 'slots', 'a.state'), 'good\n')
                f.put_block(14, 'TECHO5-TRIES 0 retry')
                self.assertEqual(m.power_on(f)[0], 'up')


class LateStarts(Case):
    def test_a_daemon_that_is_stable_only_late(self):
        f = self.flash(p12=sim.image(b'LATE 14'))
        self.settle(f, 'up', 1)
        self.assertEqual((f.message(), f.block(14)), ('boot-recovery', 'TECHO5-TRIES 0 healthy'))

    def test_a_daemon_held_off_for_maintenance(self):
        f = self.flash()
        self.settle(f, 'up', 1, self.machine(hold=1000))
        self.assertEqual(f.message(), 'boot-recovery')

    def test_the_guard_waits_while_it_is_held(self):
        boot = 'rootfs/etc/techo5/boot.sh'
        for hold, want in ((8000, 'held'), (0, 'guard')):
            f = self.flash(tries='TECHO5-TRIES 1')
            self.assertEqual(self.machine(hold=hold).run(f, boot, slot='a', kernel='STALL 60').outcome, want)

    def test_the_guard_gives_a_slow_start_fifteen_minutes(self):
        end, runs = self.machine().power_on(self.flash(p12=sim.image(b'STALL 100')))
        self.assertEqual(end, 'guard')
        self.assertGreaterEqual(runs[-1].clock, 15 * 60)


class RescueSystemItself(Case):
    ASKED = {'message': b'', 'returns': 'TECHO5-RETURN 99 asked for'}

    def test_a_userdata_that_can_only_be_read(self):
        f = self.flash(modes={16: 'readonly'}, **self.ASKED)
        sim.write(os.path.join(f.path, 'fs16', 'techo5-linux', 'ssh', 'authorized_keys'), 'a key\n')
        end, runs = self.machine().power_on(f)
        self.assertEqual(end, 'rescue')
        self.assertIn('ssh on port 22', runs[0].said)

    def test_the_wifi_comes_up_on_linux_61(self):
        # Where that kernel looks for the firmware, without which there is no wlan0 (rescue_sim).
        def said(scripts):
            end, runs = self.machine(linux='6.1', scripts=scripts).power_on(self.flash(**self.ASKED))
            self.assertEqual(end, 'rescue')
            return runs[0].said

        said_as_it_is = said({})
        self.assertIn('wlan0 after 0s', said_as_it_is)
        script = self.machine().script('init-rescue')
        without = script.replace('$BB ln -s $f /lib/firmware/', ':')
        self.assertNotEqual(without, script)
        self.assertIn('no wlan0 after 45s', said({'init-rescue': without}))

    def test_a_wifi_that_brings_the_kernel_down(self):
        # As the chip is started, or as soon as it is on any network: the fourth start leaves it out.
        for mode in ('panic', 'network'):
            with self.subTest(mode):
                f = self.flash(modes={'wifi': mode}, **self.ASKED)
                self.assertEqual(self.settle(f, 'rescue', 4), ['panic', 'panic', 'panic', 'rescue'])
                # Turned off and on it is tried again, and again only so often.
                self.assertEqual(self.settle(f, 'rescue', 4), ['panic', 'panic', 'panic', 'rescue'])

    def test_a_network_of_its_own_that_brings_the_kernel_down(self):
        f = self.flash(modes={'wifi': 'own network'}, **self.ASKED)
        m = self.machine()
        self.assertEqual([m.power_on(f)[0], m.power_on(f)[0]], ['panic', 'panic'])
        end, runs = m.power_on(f)
        self.assertEqual(end, 'rescue')
        self.assertIn('no network of its own, only a known one', runs[0].said)
        self.assertIn('wlan0 after', runs[0].said)
        # That one ran for long enough, so the next one tries everything again.
        self.assertEqual(f.block(383), 'TECHO5-MOUNT store 0 userdata 0 wifi 0')
        self.settle(f, 'rescue', 3)

    def test_the_plug_pulled_again_and_again_costs_one_start_without_wifi(self):
        f = self.flash(modes={'wifi': 'hasty'}, **self.ASKED)
        said = []
        for _ in range(5):
            end, runs = self.machine().power_on(f)
            self.assertEqual(end, 'rescue')
            said.append('left out' if 'Wi-Fi left out' in runs[0].said else 'known' if 'only a known one' in runs[0].said else 'all')
        self.assertEqual(said, ['all', 'all', 'known', 'left out', 'all'])

    def test_a_healthy_start_clears_what_crashed_it(self):
        f = self.flash(modes={'wifi': 'hasty'}, **self.ASKED)
        for _ in range(2):
            self.settle(f, 'rescue', 1)
        with open(os.path.join(f.path, 'p8'), 'r+b') as misc:
            misc.write(b'boot-recovery')
        self.settle(f, 'up', 1)
        self.assertEqual(f.block(383), 'TECHO5-MOUNT store 0 userdata 0 wifi 0')

    def test_it_says_which_image_it_is(self):
        p11 = sim.image(b'RESCUE', sim.MARK)
        f = self.flash(p11=p11, **self.ASKED)
        self.settle(f, 'rescue', 1)
        self.assertRegex(f.block(384), r'^TECHO5-RESCUE 00 image %s started' % p11[576:608].hex())

    def test_the_kept_network_goes_with_userdata(self):
        for modes, kept in (({}, None), ({16: 'broken'}, 'old\n')):
            f = self.flash(store={'rescue-wifi.conf': 'old\n'}, modes=modes)
            os.remove(os.path.join(f.path, 'fs16', 'techo5-linux', 'wpa_supplicant.conf'))
            self.settle(f, 'up', 1)
            self.assertEqual(f.store('rescue-wifi.conf'), kept)


class OlderSlot(Case):
    """A slot whose release knows nothing of the rescue system, under a new boot image: after a roll back."""

    def test_it_starts_p12_again_and_again(self):
        f = self.flash(rescue_now=False)
        self.cut_everywhere(f.copy(f.path + 'c'), ('up',), 3)
        for _ in range(6):
            self.assertEqual(self.settle(f, 'up', 1), ['up'])

    def test_it_ends_in_rescue_when_it_is_never_healthy(self):
        self.settle(self.flash(rescue_now=False, slots=(BAD,)), 'rescue', 7)


class OldBootImage(Case):
    """Units installed before 2026.12.1 keep their boot and rescue images, while an update gives them today's root
    filesystem. testdata/old-boot-image holds the two init scripts of those images, as they were at commit 72c3bea."""
    OLD = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'testdata', 'old-boot-image')

    def setUp(self):
        super().setUp()
        self.scripts = {}
        for name in ('init', 'init-rescue'):
            with open(os.path.join(self.OLD, name), encoding='utf-8') as f:
                self.scripts[name] = f.read()

    def updated(self):
        """A unit whose slot has usr/local/sbin as the root filesystem built here carries it."""
        import test_rootfs
        out = os.path.join(self.tmp, 'rootfs.tar.gz')
        test_rootfs.build.main(test_rootfs.dot_argv(os.path.join(self.tmp, 'inputs')) + ['--release', 'v0.0.0-test', '--out', out])
        f = self.flash(rescue_now=False)
        slot = os.path.join(f.path, 'fs15', 'techo5', 'slots', 'a')
        with tarfile.open(out) as tar:
            for member in tar:
                if member.name.startswith('usr/local/sbin/'):
                    tar.extract(member, slot)
        return f, os.path.join(slot, 'usr', 'local', 'sbin')

    def test_an_update_starts_healthy_on_it(self):
        f, sbin = self.updated()
        self.assertFalse(os.path.islink(os.path.join(sbin, 'techo5-rescue-now')))
        self.assertTrue(os.path.isfile(os.path.join(sbin, 'techo5-rescue-now')))
        self.assertEqual(os.readlink(os.path.join(sbin, 'reverbox-rescue-now')), 'techo5-rescue-now')
        m = self.machine(scripts=self.scripts)
        self.settle(f, 'up', 1, machine=m)
        self.assertEqual((f.message(), f.block(14), f.block(15)),
                         ('boot-recovery', 'TECHO5-TRIES 0 healthy', 'TECHO5-RETURN 0 healthy'))
        # What it writes to MISC on the way says nothing of an older slot.
        _, runs = m.power_on(f)
        self.assertNotIn('older slot', '\n'.join(line for r in runs for line in r.log))

    def test_without_the_old_name_it_takes_the_slot_for_an_older_one(self):
        f, sbin = self.updated()
        os.remove(os.path.join(sbin, 'techo5-rescue-now'))
        _, runs = self.machine(scripts=self.scripts).power_on(f)
        self.assertIn('older slot', '\n'.join(line for r in runs for line in r.log))


class RescueNow(Case):
    NOW = '/usr/local/sbin/techo5-rescue-now'

    def up(self, **kw):
        kw = dict({'tries': 'TECHO5-TRIES 0 healthy', 'returns': 'TECHO5-RETURN 0 healthy'}, **kw)
        return self.flash(**kw)

    def test_it_starts_the_rescue_system(self):
        f, m = self.up(), self.machine()
        r = m.run(f.copy(f.path + 'n'), 'init', command=self.NOW)
        self.assertEqual(r.outcome, 'reboot')
        for i in range(1, r.writes + 1):
            for how in ('before', 'after'):
                left = f.copy('%s%d%s' % (f.path, i, how))
                self.assertEqual(m.run(left, 'init', command=self.NOW, cut=(i, how)).outcome, 'cut')
                end, path = m.settle(left)
                self.assertIn(end, ('up', 'rescue'), path)
                self.assertEqual(len(path), 1)
        m.run(f, 'init', command=self.NOW)
        self.assertEqual((f.message(), f.block(15)), ('', 'TECHO5-RETURN 99 asked for'))
        self.settle(f, 'rescue', 1)

    def test_a_health_report_under_way_does_not_undo_it(self):
        with open(os.path.join(sim.LINUX, 'rootfs', 'etc', 'techo5', 'boot.sh'), encoding='utf-8') as s:
            fn = re.search(r'^rescue_healthy\(\) \{.*?^\}$', s.read(), re.S | re.M).group(0)
        f = self.up()
        self.machine().run(f, 'init', command='BB=/bin/busybox.static MISC=/dev/mmcblk0p8 S=/store/techo5\n%s\n'
                           'reboot() { rescue_healthy; /bin/reboot; }\n. %s' % (fn, self.NOW))
        self.assertEqual((f.message(), f.block(15)), ('', 'TECHO5-RETURN 99 asked for'))

    def test_without_the_rescue_system_it_does_nothing(self):
        for kw in ({'p11': FIREOS}, {'fixed': False}, {'p11': bytes(4096)}):
            with self.subTest(kw=list(kw)):
                f = self.up(**kw)
                before = f.digest()
                r = self.machine().run(f, 'init', command=self.NOW)
                self.assertEqual(r.outcome, 'ended')
                self.assertIn('nothing was changed', r.said)
                self.assertEqual((f.digest(), r.writes), (before, 0))


class FreshInstallWithLinux618(Case):
    """A first install that puts Linux 6.18 on in the same run (tools/install.py): the rescue system is written but not
    tested yet, and 6.18 goes into p12 on trial over the 6.1 image. init counts on the rescue system for as long as
    that trial lasts and its test is still to come, so a 6.18 that does not come up gives way to 6.1 again."""
    PATHS = {'misc': '/dev/mmcblk0p8', 'store': '/store/techo5'}
    OLD, TWRP = sim.image(b'OK'), sim.image(b'TWRP')

    @classmethod
    def setUpClass(cls):
        spec = importlib.util.spec_from_file_location('install', os.path.join(sim.HERE, 'install.py'))
        cls.tool = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(cls.tool)

    def twrp(self, new):
        """A unit in TWRP before its first install, with both boot images pushed."""
        return self.flash(p11=FIREOS, p12=self.TWRP, fixed=False, message=b'',
                          store={'linux.img': self.OLD, 'linux-next.img': new})

    def rescue(self, kernel=b'RESCUE'):
        return self.tool.install_rescue.tagged(sim.image(kernel, sim.MARK))

    def step_5(self):
        where = '/dev/mmcblk0p8', '/dev/mmcblk0p11', '/store/techo5'
        return '\n'.join(('said=$(%s); echo "$said"' % self.tool.rescue_clear(*where),
                          'rm -f /store/techo5/boot-trial',
                          'dd if=/store/techo5/linux.img of=/dev/mmcblk0p12 bs=1048576 2>/dev/null; sync',
                          self.tool.rescue_hold(*where)))

    def rest(self, f, new, rescue):
        """Everything the installer writes after step 5, each step fed as it is over adb."""
        with open(os.path.join(f.path, 'p11'), 'rb') as p11:
            was = hashlib.sha256(p11.read()).hexdigest()
        steps, feed = self.tool.rescue_steps(len(rescue), hashlib.sha256(rescue).hexdigest(), was,
                                             rescue[576:608].hex(), p11='/dev/mmcblk0p11', **self.PATHS)
        feed.update(image=rescue, password=b'made-up-password\n')
        steps += self.tool.trial_steps(hashlib.sha256(new).hexdigest(), len(new), len(self.OLD),
                                       p12='/dev/mmcblk0p12', **self.PATHS)
        lines = []
        for _, command, fed in steps:
            if fed:
                sim.write(os.path.join(f.path, 'fs15', fed), feed[fed])
            lines.append('( %s\n) < %s || exit 1' % (command, '/store/' + fed if fed else '/dev/null'))
        lines.append("printf 'TECHO5-TRIES 0 installed\\n' | dd of=/dev/mmcblk0p8 bs=512 seek=14 count=1 2>/dev/null; sync")
        return '\n'.join(lines)

    def installed(self, new, rescue=None):
        rescue = rescue or self.rescue()
        f = self.twrp(new)
        self.machine().run(f, 'init', command=self.step_5())
        run = self.machine().run(f, 'init', command=self.rest(f, new, rescue))
        self.assertIn('p11 holds', run.said)
        self.assertEqual((self.p12(f), f.message()), (new, 'boot-recovery'), run.said)
        self.assertEqual(f.store('boot-trial'), hashlib.sha256(new).hexdigest() + '\n')
        self.assertEqual(f.store('rescue-probe').split()[0], 'pending')
        return f

    def p12(self, f):
        with open(os.path.join(f.path, 'p12'), 'rb') as p:
            return p.read()

    def old_init(self):
        """init as it was before a trial counted like a passed test."""
        with open(os.path.join(sim.LINUX, 'init'), encoding='utf-8') as s:
            init = s.read()
        old, n = re.subn(r'\[ -e /store/techo5/rescue-fixed \] \|\|\n\t\t\{ .*?\n\t(?=fixed=)',
                         '[ -e /store/techo5/rescue-fixed ]\n\t', init, flags=re.S)
        self.assertEqual(n, 1)
        return {'init': old}

    def test_a_6_18_that_comes_up_is_kept_and_the_rescue_system_tested(self):
        new = sim.image(b'OK new')
        f = self.installed(new)
        # 6.18, the test restart, the rescue system going back, 6.18 again.
        self.assertEqual(self.settle(f, 'up', 3), ['reboot', 'reboot', 'up'])
        self.assertEqual(self.p12(f), new)
        self.assertIsNotNone(f.store('rescue-fixed'))
        self.assertEqual((f.store('boot-trial'), f.store('rescue-probe'), f.message()), (None, None, 'boot-recovery'))

    def test_a_6_18_that_does_not_come_up_gives_6_1_back(self):
        for kernel in (b'HANG', b'PANIC', b'NOWIFI', b'DIE 8', b'DIE 70', b'STALL 70', b'NOSTORE'):
            with self.subTest(kernel=kernel):
                f = self.installed(sim.image(kernel))
                path = self.settle(f, 'up', 14)
                self.assertEqual(self.p12(f), self.OLD, path)
                self.assertIsNone(f.store('boot-trial'), path)
                self.assertIsNotNone(f.store('rescue-fixed'), path)

    def test_the_power_goes_before_6_18_has_reported_itself(self):
        # The rescue system is not tested yet: one lost start of a good 6.18 is not sent there.
        new = sim.image(b'OK new')
        f = self.installed(new)
        self.assertEqual(f.take_message(), 'boot-recovery')  # the loader's part of that start
        self.machine().run(f, 'init')  # up to the switch into the slot, and there the plug is pulled
        self.assertEqual(f.message(), 'boot-recovery')
        self.assertEqual(self.settle(f, 'up', 3), ['reboot', 'reboot', 'up'])
        self.assertEqual(self.p12(f), new)
        self.assertIsNotNone(f.store('rescue-fixed'))

    def test_five_lost_starts_before_the_test_still_bring_6_1_back(self):
        f = self.installed(sim.image(b'OK new'))
        for _ in range(5):
            self.assertEqual(f.take_message(), 'boot-recovery')
            self.machine().run(f, 'init')
        path = self.settle(f, 'up', 8)
        self.assertEqual(self.p12(f), self.OLD, path)
        self.assertIsNone(f.store('boot-trial'), path)

    def healthy_once(self, then, rescue=None):
        """A unit whose 6.18 has had one healthy start and passed on to the rescue system's test, and from here on
        behaves as then."""
        f = self.installed(sim.image(b'OK new'), rescue=rescue)
        self.assertEqual(self.machine().power_on(f)[0], 'reboot')
        self.assertEqual(f.store('rescue-probe').split()[0], 'running')
        with open(os.path.join(f.path, 'p12'), 'wb') as p12:
            p12.write(sim.image(then))
        return f

    def test_a_6_18_that_fails_only_after_its_first_healthy_start_gives_6_1_back(self):
        for kernel in (b'HANG', b'PANIC', b'NOWIFI', b'DIE 8', b'DIE 70', b'STALL 70', b'NOSTORE'):
            with self.subTest(kernel=kernel):
                f = self.healthy_once(kernel)
                path = self.settle(f, 'up', 14)
                self.assertEqual(self.p12(f), self.OLD, path)
                self.assertIsNone(f.store('boot-trial'), path)
                self.assertIsNotNone(f.store('rescue-fixed'), path)
                self.assertEqual(f.message(), 'boot-recovery', path)

    def test_the_power_goes_after_the_test_while_6_18_fails(self):
        f = self.healthy_once(b'NOWIFI')
        self.assertEqual(self.machine().power_on(f)[0], 'reboot')  # the rescue system goes back
        self.cut_everywhere(f, ('up',), 14)

    def test_a_rescue_system_that_never_came_back_is_not_counted_on_later(self):
        # The test is under way and no mark says it went back: p12 writes its message as ever, and nothing loops.
        f = self.healthy_once(b'NOWIFI', rescue=self.rescue(b'HANG'))
        m = self.machine()
        self.assertEqual(m.power_on(f)[0], 'hang')  # in the broken rescue system, until the button
        self.assertEqual(m.power_on(f, vol_up=True)[0], 'not healthy')  # it runs, and nothing restarts it
        self.assertEqual(f.message(), 'boot-recovery')  # written, as on any unit: not left empty for boot_b
        self.assertEqual(m.power_on(f)[0], 'not healthy')  # the plain start stays here: no loop into boot_b

    def test_counter_check_without_the_change_in_init_it_stays_on_6_18(self):
        old = self.old_init()
        for kernel in (b'NOWIFI', b'DIE 70'):
            with self.subTest(kernel=kernel):
                new = sim.image(kernel)
                f = self.installed(new)
                sim.Machine(self.tmp, scripts=old).settle(f)
                self.assertEqual(self.p12(f), new)

    def test_the_power_goes_while_it_is_installed(self):
        # Between any two writes, so also between the rescue system's test being asked for and the trial being named,
        # and in the middle of p11 and p12.
        for kernel in (b'OK new', b'NOWIFI'):
            with self.subTest(kernel=kernel):
                new, rescue = sim.image(kernel), self.rescue()
                f = self.twrp(new)
                self.machine().run(f, 'init', command=self.step_5())
                between = halves = 0
                for what, left in self.machine().command_cuts(f, self.rest(f, new, rescue), self.pool):
                    if not isinstance(what, str):
                        continue
                    halves += self.p12(left) not in (self.OLD, new)
                    between += left.store('rescue-probe') is not None and left.store('boot-trial') is None
                    # Before the message is first asked for it is empty, as TWRP left it: Fire OS, still whole in
                    # boot_b then, as before this change.
                    wanted = 'fireos' if left.message() == '' else 'up'
                    if wanted == 'fireos':
                        self.assertRegex(what, '^(before|after) write 1:|^before write 2:')
                    end, path = sim.Machine(self.tmp).settle(left)
                    self.assertEqual(end, wanted, (what, path))
                    self.assertLessEqual(len(path), 14, (what, path))
                    self.assertIn(self.p12(left), (self.OLD, new) if kernel == b'OK new' else (self.OLD,), (what, path))
                self.assertGreater(between, 0, 'never cut between the test being asked for and the trial being named')
                self.assertGreater(halves, 0, 'the power never went while p12 was written')

    def test_a_rescue_system_that_does_not_start_makes_no_endless_restarts(self):
        broken = self.rescue(b'HANG')
        for kernel in (b'NOWIFI', b'DIE 70'):
            with self.subTest(kernel=kernel):
                f = self.installed(sim.image(kernel), rescue=broken)
                m = self.machine()
                ends = []
                while len(ends) < 8 and 'hang' not in ends:  # the tries in p12 come first
                    ends.append(m.power_on(f)[0])
                ends.append(m.power_on(f)[0])
                # It stays dark there until the plug is pulled; nothing restarts by itself after that.
                self.assertEqual(ends[-2:], ['hang', 'hang'], ends)
                # The button leads to p12 again. A system that runs ends in p12's own rescue, which stays.
                if kernel == b'NOWIFI':
                    button = []
                    while len(button) < 8 and 'p12 rescue' not in button:
                        button.append(m.power_on(f, vol_up=True)[0])
                    self.assertEqual(button[-1], 'p12 rescue', (ends, button))
                    self.assertEqual([m.power_on(f)[0], m.power_on(f)[0]], ['p12 rescue', 'p12 rescue'], button)
                else:
                    # A kernel that always dies on the way reaches no rescue of its own; the bootloader's fastboot is
                    # what is left, as it was before this change, where it restarted by itself for ever.
                    again = self.installed(sim.image(b'DIE 70'), rescue=broken)
                    self.assertEqual(sim.Machine(self.tmp, scripts=self.old_init()).settle(again)[0], 'loop')

    def test_a_good_6_18_over_a_rescue_system_that_does_not_start(self):
        new = sim.image(b'OK new')
        f = self.installed(new, rescue=self.rescue(b'HANG'))
        m = self.machine()
        self.assertEqual([m.power_on(f)[0], m.power_on(f)[0]], ['reboot', 'hang'])
        # One start with the button, and from there on it starts by itself and does not count on boot_b.
        self.assertEqual(m.power_on(f, vol_up=True)[0], 'up')
        self.assertEqual(m.power_on(f)[0], 'up')
        self.assertEqual(self.p12(f), new)
        self.assertIsNone(f.store('rescue-fixed'))
        self.assertEqual(f.store('rescue-probe').split()[0], 'failed')

    def test_what_init_writes_on_an_updated_unit_is_unchanged(self):
        # A unit that counts on its rescue system, as update-boot.py and reinstalls leave it, and one without one:
        # with no trial, with a trial, and with the test still to come.
        old = self.old_init()
        stores = {'none': {}, 'trial': trial(b'OK'), 'test to come': {'rescue-probe': 'pending 00\n'}}
        for fixed in (True, False):
            for what, store in stores.items():
                with self.subTest(fixed=fixed, store=what):
                    kw = {'fixed': fixed, 'store': store, 'p11': None if fixed else FIREOS}
                    before = self.machine(scripts=old).run(self.flash(**kw), 'init')
                    after = self.machine().run(self.flash(**kw), 'init')
                    self.assertEqual((after.outcome, after.log), (before.outcome, before.log))


class CounterCheck(Case):
    """The model finds the loop this is all about: the message written first thing, as without the rescue system."""

    def test_arming_early_is_an_endless_loop(self):
        with open(os.path.join(sim.LINUX, 'init'), encoding='utf-8') as s:
            init = s.read()
        early = init.replace('\tWANT=$msg\n', '\t:\n')
        self.assertNotEqual(early, init)

        def ends(scripts):
            found = {}
            for i in range(20, 50, STEP):
                f = self.flash(p12=sim.image(b'DIE %d' % i))
                found[i] = sim.Machine(self.tmp, scripts=scripts).settle(f)[0]
            return set(found.values())
        self.assertIn('loop', ends({'init': early}))
        self.assertEqual(ends({}), {'rescue'})


# What init and boot.sh write to MISC, the store and userdata on a unit without the rescue system, in order, as they
# did before it existed. Breadcrumbs by number: what they say depends on the kernel.
INIT = ['misc 0 [%s]', 'sync', 'crumb 1', 'crumb 2', 'crumb 3', 'crumb 4', 'misc 14 [TECHO5-TRIES 1]', 'sync',
        'crumb 5', 'crumb 6', 'crumb 7', 'sync']
BOOT = ['misc 14 [TECHO5-TRIES 0 healthy]']


class WithoutTheRescueSystem(Case):
    def writes(self, run):
        out = []
        for line in run.log:
            m = re.match(r'dd .*of=/dev/mmcblk0p8 (?:bs=512 seek=(\d+) )?.*?(\[.*\])$', line)
            if m and m.group(1) and int(m.group(1)) >= 16:
                out.append('crumb %d' % (int(m.group(1)) - 16))
            elif m:
                out.append('misc %s %s' % (m.group(1) or 0, m.group(2)))
            elif line == 'sync' or 'mmcblk' in line or '/store/' in line and not line.startswith('ln '):
                out.append(line)
        return out

    def check(self, board, message, **kw):
        kw = dict({'p11': FIREOS, 'fixed': False, 'message': b''}, **kw)
        f = self.flash(**kw)
        sim.write(os.path.join(f.path, 'p7'), b'\0' + (b'2.0.0-g7673aa2-dirty' if message == 'boot-fastboot' else b'2.0.0') + b'\0')
        m = self.machine(board=board)
        init = m.run(f, 'init')
        self.assertEqual(init.outcome, 'switch /store/techo5/slots/a')
        self.assertEqual(self.writes(init), [w % message if '%' in w else w for w in INIT])
        boot = m.run(f, 'rootfs/etc/techo5/boot.sh', slot='a')
        self.assertEqual(self.writes(boot), BOOT)
        self.assertEqual(f.message(), message)

    def test_the_writes_are_what_they_were(self):
        for message in ('boot-recovery', 'boot-fastboot'):
            with self.subTest(message=message):
                self.check('radar', message)

    def test_an_image_in_p11_that_is_not_installed_yet_changes_nothing(self):
        self.check('radar', 'boot-recovery', p11=sim.image(b'RESCUE', sim.MARK))

    def test_the_installers_file_alone_changes_nothing(self):
        self.check('radar', 'boot-recovery', fixed=True)

    def test_five_failed_starts_still_end_in_the_initramfs(self):
        f = self.flash(p11=FIREOS, fixed=False, slots=(BAD,))
        self.settle(f, 'p12 rescue', 6)


if __name__ == '__main__':
    unittest.main()
