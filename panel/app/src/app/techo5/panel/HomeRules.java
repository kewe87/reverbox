package app.techo5.panel;

import java.net.URI;
import java.net.URISyntaxException;
import java.util.Locale;

/**
 * The start page's rules as plain Java, so tools/test.sh can test them: which address may be the start
 * page, which requests the page may make over plain http, which page a command may open, and how long
 * to wait before trying a page that failed again.
 */
final class HomeRules {
    /** The longest wait between two tries at a page that will not load. */
    static final long RETRY_MAX_MS = 60_000;
    private static final long RETRY_FIRST_MS = 2_000;

    private HomeRules() {
    }

    /**
     * The address as it is kept, or null when it cannot be the start page. Empty stays empty: no start
     * page. It has to be http or https with a host and no user name in it (a password would be kept
     * and could reach a log), and plain http only for a host on the home network. An address typed
     * without a scheme is taken as https, never as plain http.
     */
    static String startUrl(String typed) {
        String s = typed == null ? "" : typed.trim();
        if (s.isEmpty()) return "";
        if (!s.contains("://")) s = "https://" + s;
        URI u = parse(s);
        if (u == null || u.getHost() == null || u.getRawUserInfo() != null) return null;
        String scheme = u.getScheme().toLowerCase(Locale.ROOT);
        if (scheme.equals("https")) return s;
        if (scheme.equals("http") && onHomeNetwork(u.getHost())) return s;
        return null;
    }

    /**
     * The corner of the screen that, held, leads from the start page to the panel's own screen and its
     * settings, and so out of kiosk mode: its top left, 96 dp each way.
     */
    static boolean exitCorner(float x, float y, float density) {
        return x >= 0 && y >= 0 && x < 96 * density && y < 96 * density;
    }

    /** Whether what was typed lets past a kiosk PIN. No PIN set lets anything past. */
    static boolean pinLets(String pin, String typed) {
        return pin.isEmpty() || pin.equals(typed);
    }

    /**
     * The percent the start page draws its text at, from what echod said after "textsize" (the device's
     * Screen text size): 100 when it has said nothing or nothing sensible. Android's own font size is
     * left out of it: the page fits itself to the screen, and text scaled on top of that wraps.
     */
    static int textZoom(String word) {
        try {
            int percent = Integer.parseInt(word);
            return percent >= 50 && percent <= 200 ? percent : 100;
        } catch (NumberFormatException e) {
            return 100;
        }
    }

    /** What the app tells echod it can do (PanelActions): no button for what would do nothing. */
    static String offer(boolean hasPage, boolean owner) {
        return "service can settings restart" + (hasPage ? " reload open" : "") + (owner ? " reboot" : "");
    }

    /** Whether url is a page of the start page's own server: the same scheme, host and port. */
    static boolean sameOrigin(String start, String url) {
        URI s = parse(start);
        if (s == null || s.getHost() == null || url == null) return false;
        int colon = url.indexOf("://");
        if (colon < 0) return false;
        // Only the authority is read: the path and query may hold what java.net.URI refuses.
        int to = colon + 3;
        while (to < url.length() && "/?#\\".indexOf(url.charAt(to)) < 0) to++;
        URI u = parse(url.substring(0, to));
        return u != null && u.getHost() != null && u.getRawUserInfo() == null
                && u.getScheme().equalsIgnoreCase(s.getScheme()) && u.getHost().equalsIgnoreCase(s.getHost())
                && port(u) == port(s);
    }

    private static int port(URI u) {
        if (u.getPort() >= 0) return u.getPort();
        return "https".equalsIgnoreCase(u.getScheme()) ? 443 : 80;
    }

    /** The origin of an address: scheme, host and port, or null. */
    static String origin(String url) {
        URI u = parse(url);
        if (u == null || u.getHost() == null) return null;
        return u.getScheme().toLowerCase(Locale.ROOT) + "://" + u.getRawAuthority();
    }

    /**
     * The line that tells echod the battery's charge, or null on a tablet with none. status is
     * Android's: 2 charging, 5 full.
     */
    static String battery(boolean present, int level, int scale, int status) {
        if (!present || level < 0 || scale <= 0 || level > scale) return null;
        return "battery " + Math.round(level * 100f / scale) + (status == 2 || status == 5 ? " 1" : " 0");
    }

    /**
     * Whether a host is on the home network by its name alone: a private, link-local or loopback
     * address, a name without a dot, or a name under a domain that is only ever local. Nothing is
     * looked up, so a public name that points home does not count.
     */
    static boolean onHomeNetwork(String host) {
        if (host == null || host.isEmpty()) return false;
        String h = host.toLowerCase(Locale.ROOT);
        if (h.startsWith("[") && h.endsWith("]")) h = h.substring(1, h.length() - 1);
        if (h.indexOf(':') >= 0) { // an IPv6 address
            return h.equals("::1") || h.startsWith("fc") || h.startsWith("fd")
                    || h.startsWith("fe8") || h.startsWith("fe9") || h.startsWith("fea") || h.startsWith("feb");
        }
        if (h.matches("[0-9.]+")) {
            String[] p = h.split("\\.", -1);
            if (p.length != 4) return false;
            int[] n = new int[4];
            for (int i = 0; i < 4; i++) {
                if (p[i].isEmpty() || p[i].length() > 3) return false;
                n[i] = Integer.parseInt(p[i]);
                if (n[i] > 255) return false;
            }
            return n[0] == 10 || n[0] == 127 || (n[0] == 172 && n[1] >= 16 && n[1] <= 31)
                    || (n[0] == 192 && n[1] == 168) || (n[0] == 169 && n[1] == 254);
        }
        if (h.endsWith(".")) h = h.substring(0, h.length() - 1);
        if (h.indexOf('.') < 0) return true;
        return h.endsWith(".local") || h.endsWith(".lan") || h.endsWith(".home") || h.endsWith(".internal")
                || h.endsWith(".home.arpa");
    }

    /**
     * Whether the page may make this request. Everything that is not plain http or an unencrypted
     * WebSocket may; those only to the start page's own host and port.
     */
    static boolean requestAllowed(String start, String request) {
        if (request == null) return false;
        int colon = request.indexOf(':');
        if (colon < 0) return false;
        String scheme = request.substring(0, colon).toLowerCase(Locale.ROOT);
        if (!scheme.equals("http") && !scheme.equals("ws")) return true;
        URI s = parse(start);
        if (s == null || s.getHost() == null || !"http".equalsIgnoreCase(s.getScheme())) return false;
        // Only the authority is read: a request's path or query may hold what java.net.URI refuses.
        int from = colon + 3;
        if (!request.startsWith("//", colon + 1)) return false;
        int to = from;
        while (to < request.length() && "/?#\\".indexOf(request.charAt(to)) < 0) to++;
        URI r = parse(scheme + "://" + request.substring(from, to));
        if (r == null || r.getHost() == null) return false;
        return r.getHost().equalsIgnoreCase(s.getHost()) && port(r.getPort()) == port(s.getPort());
    }

    /**
     * Whether url may be loaded: as the page itself (mainFrame) only from the start page's own server,
     * so that no other site can take its place on the screen; on the page, whatever requestAllowed
     * lets through.
     */
    static boolean mayLoad(String start, String url, boolean mainFrame) {
        return mainFrame ? sameOrigin(start, url) : requestAllowed(start, url);
    }

    /**
     * Where a command to open a page leads: a path ("/lovelace/kitchen") on the start page's server, or
     * a whole address on that same server. Null for anything else, and with no start page.
     */
    static String page(String start, String page) {
        URI s = parse(start);
        if (s == null || s.getHost() == null || page == null) return null;
        String origin = s.getScheme().toLowerCase(Locale.ROOT) + "://" + s.getRawAuthority();
        if (page.startsWith("/") && !page.startsWith("//") && !page.startsWith("/\\")) {
            return parse(origin + page) == null ? null : origin + page;
        }
        URI p = parse(page);
        if (p == null || p.getHost() == null || p.getRawUserInfo() != null) return null;
        boolean same = s.getScheme().equalsIgnoreCase(p.getScheme()) && s.getHost().equalsIgnoreCase(p.getHost())
                && s.getPort() == p.getPort();
        return same ? page : null;
    }

    /** The wait before try number failures + 1: two seconds, doubled each time, at most a minute. */
    static long retryMs(int failures) {
        long wait = RETRY_FIRST_MS;
        for (int i = 1; i < failures && wait < RETRY_MAX_MS; i++) wait *= 2;
        return Math.min(wait, RETRY_MAX_MS);
    }

    /** The address for a log line: scheme and host alone, never a path or a query. */
    static String forLog(String url) {
        URI u = parse(url);
        if (u == null || u.getHost() == null) return "(no address)";
        return u.getScheme() + "://" + u.getHost() + (u.getPort() < 0 ? "" : ":" + u.getPort());
    }

    private static int port(int p) {
        return p < 0 ? 80 : p;
    }

    private static URI parse(String s) {
        if (s == null || s.isEmpty()) return null;
        try {
            URI u = new URI(s);
            return u.getScheme() == null ? null : u;
        } catch (URISyntaxException e) {
            return null;
        }
    }
}
