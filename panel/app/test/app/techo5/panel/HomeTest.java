package app.techo5.panel;

/**
 * The start page's tests: when it may cover echod's picture (HomeState), and which addresses and
 * requests it may use (HomeRules). Plain Java, run by tools/test.sh; a failure throws.
 */
public final class HomeTest {
    private static int checks;

    private static void check(boolean ok, String what) {
        checks++;
        if (!ok) throw new AssertionError(what);
    }

    private static HomeState ready() {
        HomeState s = new HomeState();
        s.configured(true);
        s.loaded(true);
        s.echod("home", 0);
        return s;
    }

    public static void main(String[] args) {
        if (args.length > 0) { // the injected script, for app/test/shim-test.js
            System.out.print(HomeBridge.SCRIPT);
            return;
        }
        state();
        addresses();
        requests();
        pages();
        bridgeState();
        messages();
        origins();
        loads();
        System.out.println("Home: " + checks + " checks passed");
    }

    private static void loads(String url, boolean asPage, boolean onPage) {
        String home = "https://home.example:8123/lovelace";
        check(HomeRules.mayLoad(home, url, true) == asPage, "as the page, " + url + " is not " + asPage);
        check(HomeRules.mayLoad(home, url, false) == onPage, "on the page, " + url + " is not " + onPage);
    }

    private static void loads() {
        loads("https://home.example:8123/history", true, true);
        loads("https://elsewhere.example/", false, true); // another https site: on the page, never in its place
        loads("https://home.example/", false, true);
        loads("https://home.example:8123@elsewhere.example/", false, true);
        loads("http://home.example:8123/", false, false);
        loads("http://elsewhere.example/", false, false);
    }

    private static void state() {
        long later = HomeState.SETTLE_MS + 1;
        check(ready().up(later), "a loaded page is up while echod says home");
        check(!ready().up(HomeState.SETTLE_MS - 1), "the page came up before echod had said home long enough");
        check(ready().changesIn(0) == HomeState.SETTLE_MS, "no look again for a page waiting to come up");

        // A ringing alarm, a turn, setup: echod says busy, and the page is gone at once.
        HomeState s = ready();
        s.echod("busy", later);
        check(!s.up(later), "the page stayed over a ringing alarm (echod said busy)");
        check(!s.up(later + 100_000), "the page came back while echod still said busy");
        check(s.changesIn(later) < 0, "a busy screen waits for echod, not for time");
        // And back, without loading again, once echod has said home for a moment.
        s.echod("home", 2_000);
        check(!s.up(2_000), "the page came back the instant echod said home");
        check(s.up(2_000 + HomeState.SETTLE_MS), "the page did not come back after the alarm");
        // Home said again does not start the wait over.
        s.echod("home", 9_000);
        check(s.up(9_000), "home said again hid the page");

        for (String word : new String[] {null, "", "Home", "night", "home2"}) {
            HomeState u = ready();
            u.echod(word, later);
            check(!u.up(later + 100_000), "the page is up after echod said " + word);
        }
        HomeState never = new HomeState();
        never.configured(true);
        never.loaded(true);
        check(!never.up(100_000), "the page is up though echod has said nothing");

        HomeState none = ready();
        none.configured(false);
        check(!none.up(later), "a page is up with none set");
        none.putAside(later);
        check(!none.aside(later), "a page was put aside with none set");

        HomeState failed = ready();
        failed.loaded(false);
        check(!failed.up(later), "a page that did not load is up");

        HomeState dark = ready();
        dark.dark(true);
        check(!dark.up(later), "the page is up on a panel echod turned off");
        dark.dark(false);
        check(dark.up(later), "the page did not come back on a lit panel");

        HomeState aside = ready();
        aside.putAside(later);
        check(aside.aside(later) && !aside.up(later), "the corner did not put the page aside");
        check(aside.changesIn(later) == HomeState.ASIDE_MS, "no look again for a page put aside");
        aside.touched(later + 40_000);
        check(!aside.up(later + HomeState.ASIDE_MS), "the page came back under somebody using the screen");
        check(aside.up(later + 40_000 + HomeState.ASIDE_MS), "the page did not come back by itself");
        aside.putAside(200_000);
        aside.bringBack();
        check(!aside.aside(200_001) && aside.up(200_001), "Back did not bring the page back");
        aside.touched(300_000);
        check(aside.up(300_000), "a touch put a page aside");

        check(!HomeRules.offer(true, false).contains("reboot"), "a restart of the tablet offered without the right");
        check(HomeRules.offer(true, true).endsWith(" reboot"), "a device owner is not offered the restart");
        check(!HomeRules.offer(false, false).contains("reload"), "a reload offered with no page");

        check(HomeRules.textZoom(null) == 100 && HomeRules.textZoom("x") == 100, "no text size said is not 100 %");
        check(HomeRules.textZoom("110") == 110 && HomeRules.textZoom("70") == 70, "the chosen text size is not used");
        check(HomeRules.textZoom("0") == 100 && HomeRules.textZoom("100000") == 100, "a text size no screen has is used");

        check(HomeRules.exitCorner(10, 10, 1.5f) && HomeRules.exitCorner(143, 143, 1.5f), "the exit corner is not there");
        check(!HomeRules.exitCorner(145, 10, 1.5f) && !HomeRules.exitCorner(10, 145, 1.5f), "the exit corner is the screen");
        check(HomeRules.pinLets("", "") && HomeRules.pinLets("", "1"), "no PIN set keeps somebody out");
        check(HomeRules.pinLets("2580", "2580"), "the right PIN keeps somebody out");
        check(!HomeRules.pinLets("2580", "") && !HomeRules.pinLets("2580", "258"), "a wrong PIN lets somebody in");

        HomeState touched = ready();
        check(touched.tellTouch(later), "echod was not told of a finger on the page");
        check(!touched.tellTouch(later + HomeState.TOUCH_MS - 1), "echod was told of every finger");
        check(touched.tellTouch(later + HomeState.TOUCH_MS), "echod was not told of later fingers");
        touched.echod("busy", later);
        check(!touched.tellTouch(later + 60_000), "echod was told of a finger it sees itself");
    }

    /** What the page is said to show, when it comes up for a keep, and the marks over it. */
    private static void bridgeState() {
        long later = HomeState.SETTLE_MS + 1;
        HomeState s = ready();
        check(s.keeps(later, "timer alarm").equals("timer alarm"), "a loaded page's claims are not said");
        s.putAside(later);
        check(s.keeps(later, "timer").isEmpty(), "a page put aside is said to show the ring");
        s.bringBack();
        s.loaded(false);
        check(s.keeps(later, "timer").isEmpty(), "a page that isn't loaded is said to show the ring");

        HomeState back = ready();
        back.echod("busy", later);
        back.echod("home", later);
        check(!back.up(later), "no settling");
        back.asked(later);
        check(back.up(later), "a page asked to show a ring waits to settle while echod waits for its answer");
        back.echod("busy", later + 1);
        check(!back.up(later + 1), "a keep put the page over a busy screen");

        HomeState w = ready();
        check(w.marks(later) == 0, "a mark with nobody watching");
        w.watch("camera");
        check(w.marks(later) == HomeState.CAMERA && w.up(later), "a watched camera: no mark, or the page went");
        w.watch("room");
        check(w.marks(later) == HomeState.ROOM, "no mark for the room");
        w.watch("both");
        check(w.marks(later) == (HomeState.CAMERA | HomeState.ROOM), "not both marks");
        w.watch("something");
        check(w.marks(later) == (HomeState.CAMERA | HomeState.ROOM), "an unknown word left out a mark");
        w.putAside(later);
        check(w.marks(later) == 0, "the app's mark over echod's own screen, which has its own");
        w.bringBack();
        w.watch("none");
        check(w.marks(later) == 0, "a mark stayed");
        w.watch("camera");
        w.watch(null);
        check(w.marks(later) == 0, "a mark stayed with the control line gone");
    }

    private static void messages() {
        for (String ok : new String[] {"keeps", "keeps timer alarm volume", "kept 7", "levels on", "levels off",
                "act 1 ring.stop", "act 2 volume.set 0.5", "act 3 speaker.mute on", "act 4 reload"}) {
            check(HomeBridge.words(ok) != null, "refused: " + ok);
        }
        for (String bad : new String[] {null, "", "on", "off", "keeps a\nmic on", "kept x", "kept -1", "levels yes",
                "act ring.stop", "act 1 ring.stop\nservice reboot", "act 1 volume.set 1 2", "act 1 Ring.Stop",
                "keeps " + new String(new char[300]).replace('\0', 'a')}) {
            check(HomeBridge.words(bad) == null, "taken: " + bad);
        }

        HomeBridge limit = new HomeBridge();
        int taken = 0;
        for (int i = 0; i < 1000; i++) {
            if (limit.allow(5_000)) taken++;
        }
        check(taken == HomeBridge.BURST, "a flood: " + taken + " messages taken at once");
        check(limit.allow(6_000), "nothing taken a second after a flood");

        check(HomeBridge.isOwnAct("settings.open", false) && !HomeBridge.isOwnAct("device.restart", false),
                "a tablet restart without the right");
        check(HomeBridge.isOwnAct("device.restart", true), "a device owner cannot restart the tablet");
        check(!HomeBridge.isOwnAct("ring.stop", true), "ending a ring is echod's");
        check(HomeBridge.done("3", null).equals("{\"done\":3}"), "done");
        check(HomeBridge.done("3", "a \"b\"\n").equals("{\"done\":3,\"error\":\"a \\\"b\\\"\\u000a\"}"), "an error's text");
        check(HomeBridge.host(null, false).startsWith("{\"host\":{},\"own\":[\"reload\""), "host: " + HomeBridge.host(null, false));
    }

    private static void origins() {
        String start = "http://192.168.1.10:8123/lovelace?kiosk";
        for (String same : new String[] {"http://192.168.1.10:8123/", "HTTP://192.168.1.10:8123/x?a={b}|c",
                "http://192.168.1.10:8123"}) {
            check(HomeRules.sameOrigin(start, same), "not the same server: " + same);
        }
        for (String other : new String[] {null, "", "about:blank", "data:text/html,a", "http://192.168.1.10/",
                "http://192.168.1.10:8124/", "https://192.168.1.10:8123/", "http://192.168.1.11:8123/",
                "http://192.168.1.10:8123@example.org/", "http://user@192.168.1.10:8123/",
                "http://example.org/http://192.168.1.10:8123/"}) {
            check(!HomeRules.sameOrigin(start, other), "the same server: " + other);
        }
        check(HomeRules.sameOrigin("https://example.org", "https://example.org:443/a"), "the default port");
        check("http://192.168.1.10:8123".equals(HomeRules.origin(start)), "origin: " + HomeRules.origin(start));

        check("battery 81 1".equals(HomeRules.battery(true, 81, 100, 2)), "charging");
        check("battery 100 1".equals(HomeRules.battery(true, 255, 255, 5)), "full");
        check("battery 50 0".equals(HomeRules.battery(true, 50, 100, 3)), "discharging");
        check(HomeRules.battery(false, 50, 100, 2) == null, "a tablet with no battery reports one");
        check(HomeRules.battery(true, -1, 100, 2) == null && HomeRules.battery(true, 1, 0, 2) == null, "no level");
        check(HomeRules.offer(true, false).contains(" open"), "no page to open offered");
        check(!HomeRules.offer(false, false).contains("open"), "a page to open with no start page");
    }

    private static void start(String typed, String want) {
        String got = HomeRules.startUrl(typed);
        check(want == null ? got == null : want.equals(got), "startUrl(" + typed + ") = " + got + ", want " + want);
    }

    private static void addresses() {
        start("", "");
        start("   ", "");
        start(null, "");
        start("https://example.org/lovelace/0", "https://example.org/lovelace/0");
        start(" example.org ", "https://example.org");
        for (String home : new String[] {"http://192.168.1.10:8123/lovelace?kiosk", "http://10.0.0.5", "http://172.16.0.1",
                "http://172.31.255.254", "http://169.254.1.1", "http://127.0.0.1:8000", "http://homeassistant:8123",
                "http://homeassistant.local:8123", "http://ha.home.arpa", "http://ha.lan", "http://[fd00::1]:8123",
                "http://[fe80::1]", "http://[::1]:8123"}) {
            start(home, home);
        }
        for (String away : new String[] {"http://example.org", "http://8.8.8.8", "http://172.32.0.1", "http://172.15.0.1",
                "http://192.169.0.1", "http://192.168.1.10.example.org", "http://[2001:db8::1]", "http://999.1.1.1",
                "ftp://192.168.1.10", "file:///sdcard/a.html", "javascript://alert", "http://", "http://user:pw@192.168.1.10",
                "https://user@example.org", "http://exa mple"}) {
            start(away, null);
        }
    }

    private static void allowed(String start, String request, boolean want) {
        check(HomeRules.requestAllowed(start, request) == want,
                "requestAllowed(" + start + ", " + request + ") is not " + want);
    }

    private static void requests() {
        String home = "http://192.168.1.10:8123/lovelace";
        allowed(home, "http://192.168.1.10:8123/static/a.js?v={1}|2", true);
        allowed(home, "ws://192.168.1.10:8123/api/websocket", true);
        allowed(home, "https://example.org/font.woff", true);
        allowed(home, "wss://example.org/socket", true);
        allowed(home, "data:image/png;base64,AA==", true);
        allowed(home, "blob:http://192.168.1.10:8123/x", true);
        allowed(home, "http://192.168.1.11:8123/", false);
        allowed(home, "http://192.168.1.10/", false);
        allowed(home, "http://192.168.1.10:8124/", false);
        allowed(home, "http://example.org/", false);
        allowed(home, "ws://192.168.1.11:8123/", false);
        allowed(home, "http://192.168.1.10:8123@example.org/", false);
        allowed(home, "http:/nothing", false);
        allowed(home, null, false);
        allowed("http://ha.local", "http://ha.local:80/x", true);
        allowed("https://example.org", "http://example.org/", false);
        allowed("", "http://192.168.1.10/", false);
    }

    private static void page(String start, String page, String want) {
        String got = HomeRules.page(start, page);
        check(want == null ? got == null : want.equals(got), "page(" + start + ", " + page + ") = " + got + ", want " + want);
    }

    private static void pages() {
        String home = "http://192.168.1.10:8123/lovelace/0";
        page(home, "/lovelace/1", "http://192.168.1.10:8123/lovelace/1");
        page(home, "http://192.168.1.10:8123/energy", "http://192.168.1.10:8123/energy");
        page(home, "http://192.168.1.11:8123/energy", null);
        page(home, "https://192.168.1.10:8123/energy", null);
        page(home, "//example.org/", null);
        page(home, "/\\example.org/", null);
        page(home, "lovelace", null);
        page(home, null, null);
        page("", "/lovelace", null);

        check(HomeRules.retryMs(1) == 2_000, "the first wait");
        check(HomeRules.retryMs(2) == 4_000, "the second wait");
        check(HomeRules.retryMs(5) == 32_000, "the fifth wait");
        check(HomeRules.retryMs(6) == HomeRules.RETRY_MAX_MS, "the longest wait");
        check(HomeRules.retryMs(1_000) == HomeRules.RETRY_MAX_MS, "the longest wait, long after");
        check(HomeRules.forLog("http://ha.local:8123/x?token=abc").equals("http://ha.local:8123"), "a query in the log");
    }
}
