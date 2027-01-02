package app.techo5.panel;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.graphics.Bitmap;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.http.SslError;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import android.util.Log;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.view.WindowManager;
import android.webkit.CookieManager;
import android.webkit.GeolocationPermissions;
import android.webkit.PermissionRequest;
import android.webkit.RenderProcessGoneDetail;
import android.webkit.ServiceWorkerClient;
import android.webkit.ServiceWorkerController;
import android.webkit.SslErrorHandler;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebResourceResponse;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.FrameLayout;
import android.widget.TextView;

import java.io.ByteArrayInputStream;
import java.util.Collections;

/**
 * A web page of the owner's as the panel's start view: a WebView laid over echod's picture, shown only
 * while echod says its clock alone has the screen (HomeState). The page stays loaded while it is away,
 * so it is back at once. With no address set none of this does anything. A page that will not load, or
 * a renderer that dies, leaves echod's picture up and is tried again, waiting longer each time.
 *
 * A page that uses window.homeView (PageBridge) shows what would otherwise be echod's to draw. echod's
 * own surfaces then come only when asked for: by the page ("settings.open") or by holding the top left
 * corner, which puts the page aside. Back brings it back.
 */
final class WebHome {
    private static final String TAG = "techo5-panel";
    // A page that has said nothing for this long is taken to have failed.
    private static final long LOAD_MS = 60_000;
    // A page up this long ends a run of failures: the next one is tried again soon.
    private static final long STEADY_MS = 60_000;

    // What echod last said after "screen" (ControlLink), null while it has said nothing.
    private static volatile String said;
    // The percent the page's text is drawn at (HomeRules.textZoom), kept when echod goes away.
    private static volatile int textZoom = 100;
    private static volatile WebHome live;
    private static final Handler main = new Handler(Looper.getMainLooper());

    private final Activity activity;
    private final Runnable fullScreen;
    private final HomeState state = new HomeState();
    /** The view waiting for a size before it loads, or null. */
    private WebView unsized;
    /** How long the top left corner is held for echod's screen. */
    private static final long EXIT_HOLD_MS = 3_000;

    private final Runnable wayOut = new Runnable() {
        @Override
        public void run() {
            aside();
        }
    };
    /** A finger is down in the corner: the page's WebView must not take the hold for a selection. */
    private boolean cornerHeld;
    private final PageBridge bridge;
    private final Marks marks;
    private final FrameLayout layer;
    private final TextView gear;
    private HomeSettings settings;
    private WebView web;
    private String target;
    // The start page's address as the WebView's own threads read it (shouldInterceptRequest).
    private volatile String start = "";
    private boolean failed;
    private boolean finished;
    private int failures;
    private boolean shown;
    private boolean windowChanged;
    private boolean paused;
    private int light = 255;
    private ConnectivityManager.NetworkCallback network;

    private final Runnable look = new Runnable() {
        @Override
        public void run() {
            settle();
        }
    };
    private final Runnable retry = new Runnable() {
        @Override
        public void run() {
            if (web == null) create();
            else load(target);
        }
    };
    private final Runnable slow = new Runnable() {
        @Override
        public void run() {
            fail("no answer in " + LOAD_MS / 1000 + " seconds");
        }
    };
    private final Runnable steady = new Runnable() {
        @Override
        public void run() {
            failures = 0;
        }
    };

    /** Over the activity's content. fullScreen puts the panel's own full screen back. */
    WebHome(Activity activity, Runnable fullScreen) {
        this.activity = activity;
        this.fullScreen = fullScreen;
        layer = new FrameLayout(activity);
        gear = new TextView(activity);
        gear.setText("\u2699");
        gear.setTextSize(28);
        gear.setTextColor(0xffffffff);
        gear.setBackgroundColor(0x99000000);
        gear.setGravity(Gravity.CENTER);
        gear.setContentDescription("Start page settings");
        gear.setVisibility(View.GONE);
        gear.setOnClickListener(new View.OnClickListener() {
            @Override
            public void onClick(View v) {
                activity.startActivity(new Intent(activity, HomeSettingsActivity.class));
            }
        });
        int size = Math.round(56 * activity.getResources().getDisplayMetrics().density);
        layer.addView(gear, new FrameLayout.LayoutParams(size, size, Gravity.BOTTOM | Gravity.END));
        marks = new Marks(activity);
        layer.addView(marks, new FrameLayout.LayoutParams(FrameLayout.LayoutParams.WRAP_CONTENT,
                FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.TOP | Gravity.END));
        bridge = new PageBridge(activity, main, new PageBridge.Own() {
            @Override
            public void act(String name) {
                if (name.equals("settings.open")) aside();
                else if (name.equals("reload")) reload();
                else if (name.equals("app.restart")) PanelActions.run(WebHome.this.activity, "restart");
                else if (name.equals("device.restart")) PanelActions.run(WebHome.this.activity, "reboot");
            }
        });
        activity.addContentView(layer, new ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT,
                ViewGroup.LayoutParams.MATCH_PARENT));
        state.echod(said, SystemClock.elapsedRealtime());
        live = this;
        read();
    }

    /** What echod said after "screen", null when the control line is gone. From any thread. */
    static void screen(String word) {
        said = word;
        main.post(new Runnable() {
            @Override
            public void run() {
                WebHome h = live;
                if (h == null) return;
                h.state.echod(said, SystemClock.elapsedRealtime());
                h.settle();
            }
        });
    }

    /** What echod said after "textsize". From any thread. */
    static void textSize(String word) {
        textZoom = HomeRules.textZoom(word);
        main.post(new Runnable() {
            @Override
            public void run() {
                WebHome h = live;
                if (h != null) h.zoomText();
            }
        });
    }

    /** Set outright, so Android's font size never scales the page's text. */
    private void zoomText() {
        if (web != null) web.getSettings().setTextZoom(textZoom);
    }

    /** What echod said after "watch", null when the control line is gone. From any thread. */
    static void watch(final String word) {
        main.post(new Runnable() {
            @Override
            public void run() {
                WebHome h = live;
                if (h == null) return;
                h.state.watch(word);
                h.settle();
            }
        });
    }

    /** An "ev_..." line from echod, for the page. From any thread. */
    static void event(final String line) {
        main.post(new Runnable() {
            @Override
            public void run() {
                WebHome h = live;
                if (h == null) return;
                // Something to show: the page is wanted now, not after it has settled.
                if (line.startsWith("ev_keep ") && !line.contains("\"show\":[]")) {
                    h.state.asked(SystemClock.elapsedRealtime());
                    h.settle();
                }
                h.bridge.event(line);
            }
        });
    }

    /** echod has connected to the control line. From any thread. */
    static void connected() {
        main.post(new Runnable() {
            @Override
            public void run() {
                WebHome h = live;
                if (h == null) return;
                h.bridge.connected();
                h.settle();
            }
        });
    }

    /** The settings were changed: taken up at once. On the main thread. */
    static void changed() {
        WebHome h = live;
        if (h != null) h.read();
        ControlLink.offerActions(); // a reload is offered only with a page
    }

    /** Loads the start page again. False with none. On the main thread. */
    static boolean reload() {
        WebHome h = live;
        if (h == null || h.settings.url.isEmpty()) return false;
        if (h.web != null) h.web.clearCache(true); // a reload asked for fetches the page anew
        h.goTo(h.settings.url);
        return true;
    }

    /** Opens a page on the start page's server (HomeRules.page). False for any other. On the main thread. */
    static boolean open(String page) {
        WebHome h = live;
        if (h == null) return false;
        String url = HomeRules.page(h.settings.url, page);
        if (url == null) return false;
        h.state.bringBack();
        h.goTo(url);
        h.settle();
        return true;
    }

    /** Throws the WebView away and makes a new one on the start page. False with none. On the main thread. */
    static boolean restart() {
        WebHome h = live;
        if (h == null || h.settings.url.isEmpty()) return false;
        h.drop();
        h.failures = 0;
        h.target = h.settings.url;
        h.create();
        return true;
    }

    /** One line on where things stand, for the command that asks. On the main thread. */
    static String status() {
        WebHome h = live;
        if (h == null) return "no screen";
        return "page=" + (h.settings.url.isEmpty() ? "none" : HomeRules.forLog(h.settings.url))
                + " echod=" + (said == null ? "silent" : said) + " loaded=" + h.finished + " up=" + h.shown
                + " bridge=" + h.bridge.up() + " failures=" + h.failures + " fullscreen=" + h.settings.fullscreen
                + " keep_awake=" + h.settings.keepAwake + " kiosk=" + h.settings.kiosk;
    }

    void resume() {
        paused = false;
        Kiosk.apply(activity, settings.kiosk);
        if (web != null) web.onResume();
        zoomText();
        read();
        applyWindow();
    }

    void pause() {
        paused = true;
        bridge.settle(state, true); // a page that isn't drawn shows nothing
        if (web != null) web.onPause();
        CookieManager.getInstance().flush(); // the page's sign-in, kept across a power cut
    }

    void destroy() {
        if (live == this) live = null;
        drop();
        watchNetwork(false);
        main.removeCallbacks(look);
    }

    /** The panel's backlight, 0 to 255, after the activity has set the window for it. */
    void backlight(int level) {
        light = level;
        state.dark(level == 0);
        settle();
        applyWindow();
    }

    void touched() {
        long now = SystemClock.elapsedRealtime();
        if (state.tellTouch(now)) ControlLink.tell("touched");
        state.touched(now);
        settle();
    }

    /** A finger anywhere on the screen: one held in the top left corner puts the page aside. */
    void hand(MotionEvent e) {
        boolean there = HomeRules.exitCorner(e.getX(), e.getY(), activity.getResources().getDisplayMetrics().density);
        int action = e.getActionMasked();
        if (action == MotionEvent.ACTION_DOWN && !settings.url.isEmpty() && there) {
            cornerHeld = true;
            main.postDelayed(wayOut, EXIT_HOLD_MS);
        } else if (action != MotionEvent.ACTION_MOVE || !there) {
            if (action != MotionEvent.ACTION_MOVE) cornerHeld = false;
            main.removeCallbacks(wayOut);
        }
    }

    /** echod's screen (its drawer, alarms and settings, and the way to the app's own) over the page. */
    private void aside() {
        state.putAside(SystemClock.elapsedRealtime());
        settle();
    }

    /** Back: from echod's screen to the page. False with no start page, for Android to do as it did. */
    boolean back() {
        if (settings.url.isEmpty()) return settings.kiosk; // nothing is behind the panel in kiosk mode
        state.bringBack();
        settle();
        return true;
    }

    private void read() {
        HomeSettings now = HomeSettings.read(activity);
        HomeSettings was = settings;
        settings = now;
        start = now.url;
        if (was != null && was.kiosk != now.kiosk) Kiosk.apply(activity, now.kiosk);
        state.configured(!now.url.isEmpty());
        if (now.url.isEmpty()) {
            drop();
            watchNetwork(false);
        } else {
            watchNetwork(true);
            if (was == null || !now.url.equals(was.url)) {
                drop();
                failures = 0;
                target = now.url;
                create();
            }
        }
        settle();
        applyWindow(); // the settings of a page that is up may have changed
    }

    private void goTo(String url) {
        target = url;
        if (web == null) create();
        else load(url);
    }

    /** Shows or hides the page for what HomeState says now, and looks again when time alone changes it. */
    private void settle() {
        long now = SystemClock.elapsedRealtime();
        main.removeCallbacks(look);
        boolean up = web != null && state.up(now);
        if (web != null) web.setVisibility(up ? View.VISIBLE : View.INVISIBLE);
        gear.setVisibility(state.aside(now) ? View.VISIBLE : View.GONE);
        marks.show(web != null ? state.marks(now) : 0);
        bridge.settle(state, paused);
        if (up != shown) {
            shown = up;
            Log.i(TAG, "start page: " + (up ? "up" : "away"));
            if (up) web.requestFocus();
            applyWindow();
        }
        long wait = state.changesIn(now);
        if (wait >= 0) main.postDelayed(look, wait + 1);
    }

    /**
     * The window as the settings have it while the page is up, and as the panel has it otherwise. While
     * no page has been up the window is left alone.
     */
    @SuppressWarnings("deprecation")
    private void applyWindow() {
        Window w = activity.getWindow();
        boolean pageUp = shown && web != null;
        if (!pageUp && !windowChanged) return;
        windowChanged = pageUp;
        if (pageUp && !settings.keepAwake) w.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        else if (light > 0) w.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        if (pageUp && !settings.fullscreen && !settings.kiosk) {
            w.clearFlags(WindowManager.LayoutParams.FLAG_FULLSCREEN);
            w.getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_VISIBLE);
        } else {
            w.addFlags(WindowManager.LayoutParams.FLAG_FULLSCREEN);
            fullScreen.run();
        }
    }

    private void create() {
        main.removeCallbacks(retry);
        if (settings.url.isEmpty() || web != null) return;
        try {
            web = new WebView(activity);
        } catch (RuntimeException e) { // no WebView on this tablet, or one being updated
            Log.w(TAG, "start page: no WebView: " + e.getMessage());
            failures++;
            main.postDelayed(retry, HomeRules.retryMs(failures));
            return;
        }
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true); // where Home Assistant keeps its sign-in
        s.setDatabaseEnabled(true);
        s.setMediaPlaybackRequiresUserGesture(false);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        zoomText();
        web.setVisibility(View.INVISIBLE);
        // In kiosk mode, and in the corner, a held finger selects no text: Android's selection would take
        // the hold on the corner for itself. A page's own long press is its script's, and goes on as before.
        web.setOnLongClickListener(new View.OnLongClickListener() {
            @Override
            public boolean onLongClick(View v) {
                return settings.kiosk || cornerHeld;
            }
        });
        web.setWebViewClient(new Page());
        web.setWebChromeClient(new Refusing());
        ServiceWorkerController.getInstance().setServiceWorkerClient(new ServiceWorkerClient() {
            @Override
            public WebResourceResponse shouldInterceptRequest(WebResourceRequest request) {
                return refusal(request);
            }
        });
        layer.addView(web, 0, new FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT,
                FrameLayout.LayoutParams.MATCH_PARENT));
        if (paused) web.onPause();
        load(target == null ? settings.url : target);
    }

    private void load(String url) {
        main.removeCallbacks(retry);
        main.removeCallbacks(slow);
        main.removeCallbacks(steady);
        failed = false;
        if (web.getWidth() == 0 || web.getHeight() == 0) {
            loadOnceSized();
            return;
        }
        Log.i(TAG, "start page: loading " + HomeRules.forLog(url));
        web.loadUrl(url);
        main.postDelayed(slow, LOAD_MS);
    }

    /**
     * Loads once the view has a size. An app started with the display off isn't laid out until the
     * display comes on, and a page loaded before that sizes itself, a WebGL canvas say, to nothing.
     */
    private void loadOnceSized() {
        if (unsized == web) return; // already waiting
        unsized = web;
        web.addOnLayoutChangeListener(new View.OnLayoutChangeListener() {
            @Override
            public void onLayoutChange(final View v, int left, int top, int right, int bottom,
                    int oldLeft, int oldTop, int oldRight, int oldBottom) {
                if (right <= left || bottom <= top) return;
                v.removeOnLayoutChangeListener(this);
                main.post(new Runnable() {
                    @Override
                    public void run() {
                        if (web != v) return; // dropped meanwhile
                        unsized = null;
                        load(target);
                    }
                });
            }
        });
    }

    private void fail(String why) {
        if (web == null || failed) return;
        failed = true;
        finished = false;
        failures++;
        long wait = HomeRules.retryMs(failures);
        Log.w(TAG, "start page: " + why + "; trying again in " + wait / 1000 + " seconds");
        main.removeCallbacks(slow);
        main.removeCallbacks(steady);
        state.loaded(false);
        bridge.gone();
        settle();
        web.stopLoading();
        main.removeCallbacks(retry);
        main.postDelayed(retry, wait);
    }

    /** Takes the WebView away, if there is one, and every timer that goes with it. */
    private void drop() {
        main.removeCallbacks(retry);
        main.removeCallbacks(slow);
        main.removeCallbacks(steady);
        finished = false;
        failed = false;
        state.loaded(false);
        bridge.gone();
        if (web == null) return;
        WebView old = web;
        web = null;
        settle();
        layer.removeView(old);
        old.destroy();
    }

    /** A network that comes back is a reason to try a failed page at once. */
    private void watchNetwork(boolean on) {
        ConnectivityManager cm = (ConnectivityManager) activity.getSystemService(Context.CONNECTIVITY_SERVICE);
        if (cm == null || on == (network != null)) return;
        if (!on) {
            cm.unregisterNetworkCallback(network);
            network = null;
            return;
        }
        network = new ConnectivityManager.NetworkCallback() {
            @Override
            public void onAvailable(Network n) {
                main.post(new Runnable() {
                    @Override
                    public void run() {
                        if (web != null && failed) load(target);
                    }
                });
            }
        };
        cm.registerDefaultNetworkCallback(network);
    }

    /** An empty answer for a request the page may not make (HomeRules.mayLoad), else null. */
    private WebResourceResponse refusal(WebResourceRequest request) {
        if (HomeRules.mayLoad(start, request.getUrl().toString(), request.isForMainFrame())) return null;
        return new WebResourceResponse("text/plain", "utf-8", 403, "Refused", Collections.<String, String>emptyMap(),
                new ByteArrayInputStream(new byte[0]));
    }

    private final class Page extends WebViewClient {
        @Override
        public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
            return refusal(request);
        }

        @Override
        public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) {
            String scheme = request.getUrl().getScheme();
            boolean web = "http".equalsIgnoreCase(scheme) || "https".equalsIgnoreCase(scheme);
            // A page stays web pages: no intents, no store links, no plain http anywhere else, and no
            // other site in place of the start page.
            return !web || !HomeRules.mayLoad(start, request.getUrl().toString(), request.isForMainFrame());
        }

        @Override
        public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
            if (view == web && request.isForMainFrame()) fail("did not load (" + error.getDescription() + ")");
        }

        @Override
        public void onReceivedHttpError(WebView view, WebResourceRequest request, WebResourceResponse answer) {
            if (view == web && request.isForMainFrame()) fail("answered " + answer.getStatusCode());
        }

        @Override
        public void onReceivedSslError(WebView view, SslErrorHandler handler, SslError error) {
            handler.cancel();
            // The page itself, not something on it: Android says which only by the address.
            if (view == web && (!finished || error.getUrl().equals(target))) fail("a certificate Android does not trust");
        }

        @Override
        public void onPageStarted(WebView view, String url, Bitmap favicon) {
            if (view != web) return;
            bridge.gone(); // a new document: the old one's claims end with it
            settle();
        }

        @Override
        public void onPageCommitVisible(WebView view, String url) {
            if (view == web && !failed) bridge.offer(view, start);
        }

        @Override
        public void onPageFinished(WebView view, String url) {
            if (view != web || failed) return;
            bridge.offer(view, start);
            main.removeCallbacks(slow);
            main.removeCallbacks(steady);
            main.postDelayed(steady, STEADY_MS);
            finished = true;
            state.loaded(true);
            settle();
        }

        @Override
        public boolean onRenderProcessGone(WebView view, RenderProcessGoneDetail detail) {
            if (view != web) return true;
            failures++;
            long wait = HomeRules.retryMs(failures);
            Log.w(TAG, "start page: the renderer " + (detail.didCrash() ? "crashed" : "was killed")
                    + "; a new one in " + wait / 1000 + " seconds");
            drop();
            main.postDelayed(retry, wait);
            return true;
        }
    }

    /** The page gets neither the microphone, the camera nor the place: echod has the first two. */
    private static final class Refusing extends WebChromeClient {
        @Override
        public void onPermissionRequest(PermissionRequest request) {
            request.deny();
        }

        @Override
        public void onGeolocationPermissionsShowPrompt(String origin, GeolocationPermissions.Callback callback) {
            callback.invoke(origin, false, false);
        }
    }
}
