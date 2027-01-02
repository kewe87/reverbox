package app.techo5.panel;

import android.app.admin.DeviceAdminReceiver;

/**
 * What a tablet's owner can make device owner over adb, for the things Android keeps to one: restarting
 * the tablet, and holding it in this app. It asks for no policies. See docs/start-page.md.
 */
public class KioskAdmin extends DeviceAdminReceiver {
}
