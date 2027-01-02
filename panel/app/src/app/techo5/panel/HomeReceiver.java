package app.techo5.panel;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.util.Log;

/**
 * The start page from a computer: its settings and commands as a broadcast over adb, which Android
 * authorizes (USB debugging, or wireless debugging with pairing). The manifest lets only holders of
 * android.permission.DUMP send it, which adb's shell has and apps do not. See docs/start-page.md.
 */
public class HomeReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context ctx, Intent intent) {
        boolean ok = true;
        if (intent.hasExtra("url") || intent.hasExtra("fullscreen") || intent.hasExtra("keep_awake")) {
            ok = HomeSettings.save(ctx, intent.getStringExtra("url"),
                    intent.hasExtra("fullscreen") ? intent.getBooleanExtra("fullscreen", true) : null,
                    intent.hasExtra("keep_awake") ? intent.getBooleanExtra("keep_awake", true) : null);
            if (ok) WebHome.changed();
            else Log.w("techo5-panel", "start page: not an address it can be (https, or http on the home network)");
        }
        if (ok && (intent.hasExtra("kiosk") || intent.hasExtra("kiosk_pin"))) {
            HomeSettings.saveKiosk(ctx, intent.hasExtra("kiosk") ? intent.getBooleanExtra("kiosk", false) : null,
                    intent.getStringExtra("kiosk_pin"));
            WebHome.changed();
        }
        String command = intent.getStringExtra("do");
        if (ok && "reload".equals(command)) ok = WebHome.reload();
        else if (ok && "restart".equals(command)) ok = WebHome.restart();
        else if (ok && "open".equals(command)) ok = WebHome.open(intent.getStringExtra("page"));
        else if (ok && "release-owner".equals(command)) {
            ok = PanelActions.releaseOwner(ctx);
            ControlLink.offerActions();
        }
        else if (ok && command != null && !"status".equals(command)) ok = false;
        // A broadcast sent with am is ordered, so it prints these.
        setResultCode(ok ? 1 : 2);
        setResultData(WebHome.status());
    }
}
