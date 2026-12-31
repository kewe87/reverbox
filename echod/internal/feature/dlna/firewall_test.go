package dlna

import (
	"os"
	"strings"
	"testing"
)

// The image's firewall on Wi-Fi lets in what SSDP needs before its last rule drops the rest: the
// searches (UDP 1900), and IGMP, the queries a switch sends to learn which groups the device is in.
// Dropped, they went unanswered, the switch forgot the device's membership after a few minutes, and
// searches stopped reaching it (#779).
func TestTheFirewallLetsSSDPAndIGMPIn(t *testing.T) {
	b, err := os.ReadFile("../../../../tools/linux/rootfs/usr/local/sbin/techo5-firewall")
	if err != nil {
		t.Fatal(err)
	}
	script := string(b)
	// The Show's image filters Wi-Fi in a chain that ends in a DROP; the Echo 2nd gen's in INPUT itself,
	// whose policy is set to drop afterwards.
	chain, last := "$CHAIN", "iptables-legacy -A $CHAIN -j DROP"
	if !strings.Contains(script, "\nCHAIN=TECHO5-IN\n") {
		chain, last = "INPUT", "iptables-legacy -P INPUT DROP"
	}
	drop := strings.Index(script, last)
	if drop < 0 {
		t.Fatalf("no %q in the firewall", last)
	}
	for _, rule := range []string{" -p udp --dport 1900 -j ACCEPT", " -p 2 -j ACCEPT"} {
		rule = "iptables-legacy -A " + chain + rule
		if at := strings.Index(script, rule); at < 0 || at > drop {
			t.Errorf("%q is not in the firewall before %q", rule, last)
		}
	}
	// By number: a protocol name looked up and not found would fail the rule, and the chain with it.
	if strings.Contains(script, "-p igmp") {
		t.Error("IGMP is named, not numbered")
	}
}
