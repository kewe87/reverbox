package app.techo5.panel;

import android.app.Activity;
import android.net.Uri;
import android.os.Handler;
import android.os.SystemClock;
import android.util.Log;
import android.webkit.ValueCallback;
import android.webkit.WebMessage;
import android.webkit.WebMessagePort;
import android.webkit.WebView;

/**
 * The start page's end of window.homeView (HomeBridge): a message port given to the main frame of the
 * configured address alone, its messages checked and passed to echod, and echod's events passed back.
 * What the page claims to show is said to echod only while the page can show it (HomeState.keeps).
 * On the main thread throughout.
 */
final class PageBridge {
    private static final String TAG = "techo5-panel";

    /** What a page may ask that the app does itself. */
    interface Own {
        void act(String name);
    }

    private final Activity activity;
    private final Handler main;
    private final Own own;
    private final HomeBridge limit = new HomeBridge();
    private WebView web;
    private WebMessagePort port;
    private String start = "";
    private int document; // counts the documents, so a late answer about an old one is nothing
    private String claims = "";
    private String said = "";
    private boolean levels;
    private String host;

    PageBridge(Activity activity, Handler main, Own own) {
        this.activity = activity;
        this.main = main;
        this.own = own;
    }

    /** Whether the page on screen has the bridge. */
    boolean up() {
        return port != null;
    }

    /** Puts window.homeView into the document web shows, if it is one of start's server. */
    void offer(final WebView view, String start) {
        this.start = start;
        if (!HomeRules.sameOrigin(start, view.getUrl())) return;
        final int of = document;
        view.evaluateJavascript(HomeBridge.SCRIPT, new ValueCallback<String>() {
            @Override
            public void onReceiveValue(String value) {
                if (of == document && "\"new\"".equals(value)) connect(view);
            }
        });
    }

    private void connect(WebView view) {
        String origin = HomeRules.origin(start);
        if (origin == null || !HomeRules.sameOrigin(start, view.getUrl())) return;
        close();
        WebMessagePort[] ends = view.createWebMessageChannel();
        final WebMessagePort ours = ends[0];
        ours.setWebMessageCallback(new WebMessagePort.WebMessageCallback() {
            @Override
            public void onMessage(WebMessagePort from, WebMessage message) {
                if (from == port) take(message.getData());
            }
        }, main);
        web = view;
        port = ours;
        // Delivered to the main frame alone, and only while its origin is this one.
        view.postWebMessage(new WebMessage(HomeBridge.PORT, new WebMessagePort[] {ends[1]}), Uri.parse(origin));
        Log.i(TAG, "start page: homeView given to " + HomeRules.forLog(start));
        ControlLink.tell("homeview on");
    }

    /** The document is going, with whatever it claimed. */
    void gone() {
        document++;
        close();
    }

    private void close() {
        claims = "";
        said = "";
        levels = false;
        if (port == null) return;
        try {
            port.close();
        } catch (IllegalStateException ignored) { // closed by the page's end going
        }
        port = null;
        web = null;
        ControlLink.tell("homeview off");
    }

    /** Says to echod what the page is left to show, when that has changed. */
    void settle(HomeState state, boolean paused) {
        if (port == null) return;
        String now = paused ? "" : state.keeps(SystemClock.elapsedRealtime(), claims);
        if (now.equals(said)) return;
        said = now;
        ControlLink.tell(("homeview keeps " + now).trim());
    }

    /** echod has connected: it has forgotten the page, so it is told again. */
    void connected() {
        if (port == null) return;
        ControlLink.tell("homeview on");
        said = "";
        if (levels) ControlLink.tell("homeview levels on");
    }

    private void take(String message) {
        if (web == null || !HomeRules.sameOrigin(start, web.getUrl()) || !limit.allow(SystemClock.elapsedRealtime())) return;
        String[] w = HomeBridge.words(message);
        if (w == null) return;
        if (w[0].equals("keeps")) {
            claims = message.trim().substring("keeps".length()).trim();
            return; // said by the next settle, which the caller makes
        }
        if (w[0].equals("levels")) levels = w[1].equals("on");
        if (!w[0].equals("act")) {
            ControlLink.tell("homeview " + message.trim());
            return;
        }
        String id = w[1], name = w[2];
        boolean owner = PanelActions.isOwner(activity);
        if (HomeBridge.isOwnAct(name, owner)) {
            post(HomeBridge.done(id, null));
            own.act(name);
        } else if (!ControlLink.connected()) {
            post(HomeBridge.done(id, "not connected"));
        } else {
            ControlLink.tell("homeview " + message.trim());
        }
    }

    /** A line from echod: "ev_name {...}", or "ev_done id answer". */
    void event(String line) {
        int space = line.indexOf(' ');
        if (space < 0) return;
        String name = line.substring("ev_".length(), space), rest = line.substring(space + 1);
        if (name.equals("done")) {
            int then = rest.indexOf(' ');
            if (then < 0 || !rest.substring(0, then).matches("[0-9]{1,9}")) return;
            String answer = rest.substring(then + 1);
            post(HomeBridge.done(rest.substring(0, then), answer.equals("ok") ? null : answer));
        } else if (name.equals("host")) {
            host = rest;
            post(HomeBridge.host(host, PanelActions.isOwner(activity)));
        } else {
            post("{\"name\":" + HomeBridge.quote(name) + ",\"data\":" + rest + "}");
        }
    }

    private void post(String json) {
        if (port == null) return;
        try {
            port.postMessage(new WebMessage(json));
        } catch (IllegalStateException e) {
            Log.w(TAG, "start page: homeView: " + e.getMessage());
        }
    }
}
