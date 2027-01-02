package app.techo5.panel;

import android.app.admin.DevicePolicyManager;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;

/**
 * The app's service actions, which echod offers in Home Assistant and on its settings screen: the app
 * says which it can do ("service can ..."), echod asks for one ("service restart"). See
 * docs/screen-protocol.md.
 */
final class PanelActions {
    private static final String TAG = "techo5-panel";

    private PanelActions() {
    }

    static String offer(Context ctx) {
        return HomeRules.offer(!HomeSettings.read(ctx).url.isEmpty(), isOwner(ctx));
    }

    /** Whether Android has made the app device owner, which is what lets it restart the tablet. */
    static boolean isOwner(Context ctx) {
        DevicePolicyManager dpm = ctx.getSystemService(DevicePolicyManager.class);
        return dpm != null && dpm.isDeviceOwnerApp(ctx.getPackageName());
    }

    /** Gives device owner up again. Android lets nothing but the app itself do this. */
    @SuppressWarnings("deprecation")
    static boolean releaseOwner(Context ctx) {
        if (!isOwner(ctx)) return false;
        DevicePolicyManager dpm = ctx.getSystemService(DevicePolicyManager.class);
        // What the right set up outlives it, so it goes first: the home screen held and the lock.
        ComponentName admin = new ComponentName(ctx, KioskAdmin.class);
        dpm.clearPackagePersistentPreferredActivities(admin, ctx.getPackageName());
        dpm.setLockTaskPackages(admin, new String[0]);
        dpm.clearDeviceOwnerApp(ctx.getPackageName());
        Log.i(TAG, "service: device owner given up");
        return true;
    }

    /** Whether kiosk mode is on, as echod is told. */
    static String kiosk(Context ctx) {
        return "kiosk " + (HomeSettings.read(ctx).kiosk ? "on" : "off");
    }

    /** Kiosk mode from Home Assistant: kept, taken up and said back. */
    static void setKiosk(final Context ctx, final boolean on) {
        HomeSettings.saveKiosk(ctx, on, null);
        new Handler(Looper.getMainLooper()).post(new Runnable() {
            @Override
            public void run() {
                Log.i(TAG, "kiosk mode " + (on ? "on" : "off"));
                WebHome.changed();
            }
        });
    }

    /** A page Home Assistant asked for; only one on the start page's server is shown (HomeRules.page). */
    static void open(final String page) {
        new Handler(Looper.getMainLooper()).post(new Runnable() {
            @Override
            public void run() {
                // Without the address in the log: it may carry what isn't for one.
                if (WebHome.open(page)) Log.i(TAG, "service: open");
                else Log.w(TAG, "service: open: not a page of the start page's server; refused");
            }
        });
    }

    /** One action echod asked for. */
    static void run(final Context ctx, final String what) {
        new Handler(Looper.getMainLooper()).post(new Runnable() {
            @Override
            public void run() {
                Log.i(TAG, "service: " + what);
                try {
                    if (what.equals("reload")) {
                        WebHome.reload();
                    } else if (what.equals("settings")) {
                        ctx.startActivity(new Intent(ctx, HomeSettingsActivity.class)
                                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
                    } else if (what.equals("restart")) {
                        RestartActivity.restart(ctx);
                    } else if (what.equals("reboot") && isOwner(ctx)) {
                        ctx.getSystemService(DevicePolicyManager.class)
                                .reboot(new ComponentName(ctx, KioskAdmin.class));
                    }
                } catch (RuntimeException e) {
                    Log.w(TAG, "service: " + what + ": " + e.getMessage());
                }
            }
        });
    }
}
