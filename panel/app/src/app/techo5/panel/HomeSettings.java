package app.techo5.panel;

import android.content.Context;
import android.content.SharedPreferences;

/** The start page's settings, kept on the tablet. With no address there is no start page. */
final class HomeSettings {
    private static final String PREFS = "web_home";
    private static final String URL = "url";
    private static final String FULLSCREEN = "fullscreen";
    private static final String KEEP_AWAKE = "keep_awake";
    private static final String KIOSK = "kiosk";
    private static final String PIN = "kiosk_pin";

    final String url;
    final boolean fullscreen;
    final boolean keepAwake;

    /** Kiosk mode (Kiosk), and the PIN its settings then ask for, or "". */
    final boolean kiosk;
    final String pin;

    private HomeSettings(String url, boolean fullscreen, boolean keepAwake, boolean kiosk, String pin) {
        this.kiosk = kiosk;
        this.pin = pin;
        this.url = url;
        this.fullscreen = fullscreen;
        this.keepAwake = keepAwake;
    }

    static HomeSettings read(Context ctx) {
        SharedPreferences p = prefs(ctx);
        String url = HomeRules.startUrl(p.getString(URL, ""));
        return new HomeSettings(url == null ? "" : url, p.getBoolean(FULLSCREEN, true), p.getBoolean(KEEP_AWAKE, true),
                p.getBoolean(KIOSK, false), p.getString(PIN, ""));
    }

    /** Keeps kiosk mode and its PIN, a null left as it was. An empty PIN asks for none. */
    static void saveKiosk(Context ctx, Boolean kiosk, String pin) {
        SharedPreferences.Editor e = prefs(ctx).edit();
        if (kiosk != null) e.putBoolean(KIOSK, kiosk);
        if (pin != null) e.putString(PIN, pin);
        e.apply();
    }

    /**
     * Keeps what is given, a null left as it was. False, with nothing changed, for an address that
     * cannot be a start page (HomeRules.startUrl).
     */
    static boolean save(Context ctx, String url, Boolean fullscreen, Boolean keepAwake) {
        SharedPreferences.Editor e = prefs(ctx).edit();
        if (url != null) {
            String kept = HomeRules.startUrl(url);
            if (kept == null) return false;
            e.putString(URL, kept);
        }
        if (fullscreen != null) e.putBoolean(FULLSCREEN, fullscreen);
        if (keepAwake != null) e.putBoolean(KEEP_AWAKE, keepAwake);
        e.apply();
        return true;
    }

    private static SharedPreferences prefs(Context ctx) {
        return ctx.getApplicationContext().getSharedPreferences(PREFS, Context.MODE_PRIVATE);
    }
}
