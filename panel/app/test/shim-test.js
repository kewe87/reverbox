// Runs the script the app puts into the start page (HomeBridge.SCRIPT) against a stand-in window:
// when window.homeView appears, and what a listener that comes late is handed. Node alone.
//
//   node shim-test.js <file holding the script>
'use strict';
const assert = require('assert');
const fs = require('fs');
const vm = require('vm');

const script = fs.readFileSync(process.argv[2], 'utf8');
let checks = 0;
function check(got, want, what) {
  assert.deepStrictEqual(JSON.parse(JSON.stringify(got === undefined ? null : got)), want, what);
  checks++;
}

// A document with the script in it and the app's port: deliver is a line from the app.
function page() {
  const listeners = {}, timers = [], sent = [], events = [];
  let now = 1000;
  const window = {
    addEventListener: (type, f) => (listeners[type] = listeners[type] || []).push(f),
    dispatchEvent: (e) => events.push(e.type),
  };
  const context = vm.createContext({
    window,
    setTimeout: (f) => timers.push(f),
    Event: function (type) { this.type = type; },
    Date: { now: () => now },
  });
  const run = () => vm.runInContext(script, context);
  const first = run();
  const port = { postMessage: (s) => sent.push(s) };
  listeners.message.forEach((f) => f({
    data: 'homeview-port', origin: '', source: null, ports: [port], stopImmediatePropagation() {},
  }));
  const deliver = (x) => port.onmessage({ data: JSON.stringify(x) });
  const settle = () => { while (timers.length) timers.shift()(); };
  const late = (name) => {
    const got = [];
    window.homeView.on(name, (d) => got.push(d));
    settle();
    return got;
  };
  return { window, run, first, sent, events, deliver, late, pass: (ms) => (now += ms) };
}

const HOST = { host: { name: 'Test', can: ['ring.stop'] }, own: ['reload'] };
const RING = { seq: 1, within_ms: 1000, show: [{ what: 'timer', label: 'eggs' }] };

let p = page();
check(p.first, 'new', 'the first time');
check(p.run(), 'have', 'a second time, before the host is known');
check(p.window.homeView, null, 'no homeView before it is known what the host can do');
p.deliver(HOST);
check(p.window.homeView.host.can, ['ring.stop', 'reload'], 'host.can whole at the first look');
p.deliver(HOST);
check(p.events, ['homeviewready'], 'announced once');
check(p.run(), 'have', 'a second time, after');

p.deliver({ name: 'state', data: { volume: 0.5 } });
p.deliver({ name: 'alarms', data: { alarms: [], timers: [] } });
p.deliver({ name: 'level', data: { level: 0.7 } });
p.deliver({ name: 'keep', data: RING });
check(p.late('state'), [{ volume: 0.5 }], 'the last state, to a late listener');
check(p.late('alarms'), [{ alarms: [], timers: [] }], 'the last alarms, to a late listener');
check(p.late('level'), [], 'a level is not kept');
p.pass(9000);
check(p.late('keep'), [RING], 'a keep that still holds');
p.pass(3000);
check(p.late('keep'), [], 'not one echod has stopped asking');

p = page();
p.deliver(HOST);
p.deliver({ name: 'keep', data: RING });
p.window.homeView.keeps(['timer', 'alarm']);
check(p.late('keep'), [RING], 'a keep the page still claims');
p.window.homeView.keeps([]);
check(p.late('keep'), [], 'not one the page has stopped claiming');
check(p.sent, ['keeps timer alarm', 'keeps'], 'the claims as sent');

p = page();
p.deliver(HOST);
p.deliver({ name: 'keep', data: RING });
p.deliver({ name: 'keep', data: { seq: 2, show: [] } });
check(p.late('keep'), [], 'nothing left to show is nothing to hand on');

console.log('Shim: ' + checks + ' checks passed');
