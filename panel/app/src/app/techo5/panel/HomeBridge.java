package app.techo5.panel;

import java.util.regex.Pattern;

/**
 * window.homeView, the start page's way to show what echod would otherwise draw over it
 * (docs/start-page.md). This class is what of it is plain Java (tools/test.sh): the script put into
 * the page, what a message from it may say, and how often. WebHome carries the messages over a
 * message port that only the configured address's main frame is given.
 */
final class HomeBridge {
    /** The longest message a page may send. */
    static final int MAX_MESSAGE = 256;
    /** Messages a second, and how many may come at once. */
    static final int PER_SECOND = 40;
    static final int BURST = 80;
    /** The message that carries the port to the page. */
    static final String PORT = "homeview-port";

    private static final Pattern MESSAGE = Pattern.compile(
            "keeps(?: [a-z]{1,16}){0,16}"
            + "|kept [0-9]{1,19}"
            + "|levels (?:on|off)"
            + "|act [0-9]{1,9} [a-z]{1,16}(?:\\.[a-z]{1,16})?(?: [0-9A-Za-z.+-]{1,32})?");

    private double allowance = BURST;
    private long at;

    /** The words of a message from the page, or null for one that is none. */
    static String[] words(String message) {
        if (message == null || message.length() > MAX_MESSAGE) return null;
        String m = message.trim();
        return MESSAGE.matcher(m).matches() ? m.split(" ") : null;
    }

    /** Whether one more message may be taken now (milliseconds): a page that floods is not heard. */
    boolean allow(long now) {
        allowance = Math.min(BURST, allowance + Math.max(0, now - at) * PER_SECOND / 1000.0);
        at = now;
        if (allowance < 1) return false;
        allowance--;
        return true;
    }

    /** What the app does itself for a page, beside what echod says it does. */
    static String[] ownActs(boolean owner) {
        return owner ? new String[] {"reload", "settings.open", "app.restart", "device.restart"}
                : new String[] {"reload", "settings.open", "app.restart"};
    }

    static boolean isOwnAct(String name, boolean owner) {
        for (String a : ownActs(owner)) {
            if (a.equals(name)) return true;
        }
        return false;
    }

    /** A string as JSON. */
    static String quote(String s) {
        StringBuilder b = new StringBuilder("\"");
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            if (c == '"' || c == '\\') b.append('\\').append(c);
            else if (c < 0x20 || c == 0x2028 || c == 0x2029) b.append(String.format("\\u%04x", (int) c));
            else b.append(c);
        }
        return b.append('"').toString();
    }

    /** The answer to an act: with no error, it was done. */
    static String done(String id, String error) {
        return "{\"done\":" + id + (error == null ? "" : ",\"error\":" + quote(error)) + "}";
    }

    /** Who the page is told it is in: echod's word of itself (JSON, or null) and the app's own acts. */
    static String host(String echod, boolean owner) {
        StringBuilder own = new StringBuilder("[");
        for (String a : ownActs(owner)) {
            if (own.length() > 1) own.append(',');
            own.append(quote(a));
        }
        return "{\"host\":" + (echod == null ? "{}" : echod) + ",\"own\":" + own.append("]}");
    }

    /**
     * Readies the document it runs in, once: it answers "new" then, and "have" after. It takes a port
     * only from the app: a message from a window has an origin or a source. window.homeView appears
     * with the first word of who the host is, so host.can is whole from the first look at it. A listener
     * that comes late is handed the last state and alarms, and a keep only while it still holds: with
     * something in it, asked within the last two askings (echod asks again every 5 s), and nothing in
     * it that the page has stopped claiming since.
     */
    static final String SCRIPT = "(function(){"
            + "if(window.__homeView)return 'have';"
            + "Object.defineProperty(window,'__homeView',{value:true});"
            + "var port=null,queue=[],handlers={},last={},keptAt=0,acts={},next=1,host={name:'',can:[]},api;"
            + "function send(s){if(port)port.postMessage(s);else if(queue.length<50)queue.push(s);}"
            + "function emit(n,d){(handlers[n]||[]).slice().forEach(function(f){"
            + "try{f(d);}catch(e){setTimeout(function(){throw e;},0);}});}"
            + "function replay(n,f){var d=last[n];if(d===undefined)return;"
            + "if(n==='keep'&&!(d.show&&d.show.length&&Date.now()-keptAt<11000))return;f(d);}"
            + "function give(){if(window.homeView)return;"
            + "Object.defineProperty(window,'homeView',{value:api});"
            + "window.dispatchEvent(new Event('homeviewready'));}"
            + "function receive(m){var x=JSON.parse(m.data);"
            + "if(x.name){if(x.name!=='level')last[x.name]=x.data;if(x.name==='keep')keptAt=Date.now();"
            + "emit(x.name,x.data);}"
            + "else if(x.done){var a=acts[x.done];delete acts[x.done];"
            + "if(a){if(x.error)a.no(new Error(x.error));else a.yes();}}"
            + "else if(x.host){host.name=x.host.name||'';host.can=(x.host.can||[]).concat(x.own||[]);give();}}"
            + "window.addEventListener('message',function(e){"
            + "if(port||e.data!=='" + PORT + "'||e.origin!==''||e.source!==null||!e.ports.length)return;"
            + "e.stopImmediatePropagation();port=e.ports[0];port.onmessage=receive;"
            + "queue.splice(0).forEach(function(s){port.postMessage(s);});},true);"
            + "api=Object.freeze({"
            + "version:1,"
            + "get host(){return {kind:'tablet',name:host.name,can:host.can.slice()};},"
            + "keeps:function(l){var w=(Array.isArray(l)?l:[]).filter(function(w){"
            + "return /^[a-z]{1,16}$/.test(w);}).slice(0,16),k=last.keep;"
            + "if(k&&k.show&&k.show.some(function(i){return w.indexOf(i.what)<0;}))delete last.keep;"
            + "send(['keeps'].concat(w).join(' '));},"
            + "kept:function(s){send('kept '+Number(s));},"
            + "levels:function(on){send('levels '+(on?'on':'off'));},"
            + "on:function(n,f){(handlers[n]=handlers[n]||[]).push(f);"
            + "if(Object.prototype.hasOwnProperty.call(last,n))setTimeout(function(){replay(n,f);},0);},"
            + "off:function(n,f){handlers[n]=(handlers[n]||[]).filter(function(g){return g!==f;});},"
            + "act:function(n,d){return new Promise(function(yes,no){"
            + "if(!/^[a-z]{1,16}(\\.[a-z]{1,16})?$/.test(n)){no(new Error('unknown'));return;}"
            + "var v='';if(n==='volume.set')v=' '+Number(d&&d.level);"
            + "else if(n==='speaker.mute')v=' '+(d&&d.on?'on':'off');"
            + "var id=next++;acts[id]={yes:yes,no:no};send('act '+id+' '+n+v);});}"
            + "});"
            + "return 'new';})()";
}
