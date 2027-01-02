package app.techo5.panel;

import android.app.Activity;
import android.app.ActivityManager;
import android.app.admin.DevicePolicyManager;
import android.content.ComponentName;
import android.content.Intent;
import android.content.IntentFilter;
import android.util.Log;

/**
 * Kiosk mode: holds the tablet in the panel. With the app as device owner Android locks it in, silently,
 * and the panel is the home screen whatever was before. Without that right there is no lock to take:
 * the panel stays full screen, Back leads nowhere, the app comes back after a crash, and Home leads to
 * the panel where it is the home app. (Android's screen pinning is not used: it asks again after every
 * start, and a pin held by an app that died lets nothing else start.) The way out on the tablet is a
 * long press in the top left corner, to the app's settings; see docs/start-page.md.
 */
final class Kiosk {
    private static final String TAG = "techo5-panel";

    private Kiosk() {
    }

    static void apply(Activity activity, boolean on) {
        if (!PanelActions.isOwner(activity)) return;
        DevicePolicyManager dpm = activity.getSystemService(DevicePolicyManager.class);
        ActivityManager am = activity.getSystemService(ActivityManager.class);
        boolean held = am.getLockTaskModeState() != ActivityManager.LOCK_TASK_MODE_NONE;
        ComponentName admin = new ComponentName(activity, KioskAdmin.class);
        String pkg = activity.getPackageName();
        try {
            if (on) {
                dpm.setLockTaskPackages(admin, new String[] {pkg});
                IntentFilter home = new IntentFilter(Intent.ACTION_MAIN);
                home.addCategory(Intent.CATEGORY_HOME);
                home.addCategory(Intent.CATEGORY_DEFAULT);
                dpm.addPersistentPreferredActivity(admin, home, new ComponentName(activity, MainActivity.class));
                if (!held) activity.startLockTask();
            } else {
                if (held) activity.stopLockTask();
                dpm.clearPackagePersistentPreferredActivities(admin, pkg);
                dpm.setLockTaskPackages(admin, new String[0]);
            }
        } catch (RuntimeException e) {
            Log.w(TAG, "kiosk: " + e.getMessage());
        }
    }
}
