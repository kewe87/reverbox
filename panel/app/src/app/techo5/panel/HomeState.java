package app.techo5.panel;

/**
 * Whether the start page is what the screen shows, as plain Java (tools/test.sh). The page is up only
 * while there is one, echod says its clock alone has the screen ("screen home", docs/screen-protocol.md),
 * the page has loaded, the panel is lit and nobody has put it aside. Anything echod has not said, a word
 * not known, or a lost control line counts as busy, so echod's picture is never covered by mistake.
 */
final class HomeState {
    /** How long echod has to say home before the page comes back, so one busy moment after another does not flicker. */
    static final long SETTLE_MS = 600;
    /** How long a page put aside stays away once nobody touches the screen. */
    static final long ASIDE_MS = 60_000;
    /** echod is told of fingers on the page no more often than this. */
    static final long TOUCH_MS = 5_000;
    /** After a keep the page comes up without settling: echod waits a second for its answer. */
    static final long ASKED_MS = 2_000;
    /** The camera is sent to somebody, and the room's sound is (marks). */
    static final int CAMERA = 1;
    static final int ROOM = 2;

    private long askedAt = -ASKED_MS;
    private int watched;
    private boolean configured;
    private boolean home;
    private long homeSince;
    private boolean loaded;
    private boolean dark;
    private long asideUntil;
    private long toldTouch = -TOUCH_MS;

    /** A start page is set, or not. */
    void configured(boolean is) {
        configured = is;
        if (!is) asideUntil = 0;
    }

    /** What echod said after "screen", or null when the control line is gone. */
    void echod(String word, long now) {
        boolean is = "home".equals(word);
        if (is && !home) homeSince = now;
        home = is;
    }

    void loaded(boolean is) {
        loaded = is;
    }

    void dark(boolean is) {
        dark = is;
    }

    /** Puts the page aside for echod's screen (its drawer, alarms and settings). */
    void putAside(long now) {
        if (configured) asideUntil = now + ASIDE_MS;
    }

    /** Back from there to the page. */
    void bringBack() {
        asideUntil = 0;
    }

    /** echod has put something to the page to show (a keep): the page is wanted at once, if it is wanted. */
    void asked(long now) {
        askedAt = now;
    }

    /** What echod said after "watch": who sees or hears the room; null when the control line is gone. */
    void watch(String word) {
        if (word == null || word.equals("none")) watched = 0;
        else if (word.equals("camera")) watched = CAMERA;
        else if (word.equals("room")) watched = ROOM;
        else watched = CAMERA | ROOM; // not known: marked rather than missed
    }

    /** What is to be marked over the page: CAMERA, ROOM, both or nothing. Nothing while it is away. */
    int marks(long now) {
        return up(now) ? watched : 0;
    }

    /**
     * What the page is said to show, of what it claims: nothing while it can't show anything, so that
     * echod draws it.
     */
    String keeps(long now, String claims) {
        return configured && loaded && !aside(now) ? claims : "";
    }

    /** A touch on the screen: a page put aside stays aside for as long as somebody is using what is there. */
    void touched(long now) {
        if (aside(now)) asideUntil = now + ASIDE_MS;
    }

    /**
     * A finger on the page is one echod never sees, and its waits for a screen nobody uses would run
     * on: whether to tell it of this one.
     */
    boolean tellTouch(long now) {
        if (!up(now) || now - toldTouch < TOUCH_MS) return false;
        toldTouch = now;
        return true;
    }

    boolean aside(long now) {
        return configured && now < asideUntil;
    }

    boolean up(long now) {
        return ready() && !aside(now) && settled(now);
    }

    private boolean settled(long now) {
        return now - homeSince >= SETTLE_MS || now - askedAt < ASKED_MS;
    }

    /** How long until what up or aside says changes by time alone, or -1 when only an event can change it. */
    long changesIn(long now) {
        long next = -1;
        if (aside(now)) next = asideUntil - now;
        else if (ready() && !settled(now)) next = SETTLE_MS - (now - homeSince);
        return next;
    }

    private boolean ready() {
        return configured && home && loaded && !dark;
    }
}
