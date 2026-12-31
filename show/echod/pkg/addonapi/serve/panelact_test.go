package serve

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// acted is what the fake device was told to end by panel.act.
var acted struct {
	sync.Mutex
	did []string
}

func (d *fakeDevice) PanelAct(do string, shown []addonapi.KeptItem) error {
	acted.Lock()
	defer acted.Unlock()
	acted.did = append(acted.did, do)
	return nil
}

func actedSince() []string {
	acted.Lock()
	defer acted.Unlock()
	did := acted.did
	acted.did = nil
	return did
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *addonapi.Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("%v, want %s", err, code)
	}
	if did := actedSince(); len(did) != 0 {
		t.Fatalf("refused, and the device still did %v", did)
	}
}

var alarmUp = []addonapi.KeptItem{{What: addonapi.KeepAlarm, Label: "Wake up"}}

// A view ends what it was asked to show and has confirmed, with the seq of any ask of that same show.
func TestPanelAct(t *testing.T) {
	r, c := keepRig(t, addonapi.KeepAlarm, addonapi.KeepVoice)
	actedSince()
	r.s.PanelKeep("meals", alarmUp)
	first := nextKeep(t, c)

	// Not before panel.kept.
	wantCode(t, c.PanelAct(ctx(t), first.Seq, addonapi.ActRingStop), addonapi.CodeNotFound)

	if err := c.PanelKept(ctx(t), first.Seq); err != nil {
		t.Fatal(err)
	}
	// Not for what was not shown.
	wantCode(t, c.PanelAct(ctx(t), first.Seq, addonapi.ActNotifyDismiss), addonapi.CodeNotFound)
	wantCode(t, c.PanelAct(ctx(t), first.Seq, addonapi.ActVoiceStop), addonapi.CodeNotFound)
	// Nor anything but the four.
	wantCode(t, c.PanelAct(ctx(t), first.Seq, "volume.set"), addonapi.CodeBadRequest)

	// Asked again for the same: the seq confirmed still stands, and so does the new one.
	r.advance(addonapi.PanelKeepAskAgain)
	r.s.PanelKeep("meals", alarmUp)
	again := nextKeep(t, c)
	if again.Seq == first.Seq {
		t.Fatalf("not asked again: %+v", again)
	}
	for _, seq := range []uint64{first.Seq, again.Seq} {
		if err := c.PanelAct(ctx(t), seq, addonapi.ActRingSnooze); err != nil {
			t.Fatal(err)
		}
	}
	if did := actedSince(); !slices.Equal(did, []string{addonapi.ActRingSnooze, addonapi.ActRingSnooze}) {
		t.Fatalf("the device did %v", did)
	}
	// Not a seq nobody sent.
	wantCode(t, c.PanelAct(ctx(t), again.Seq+1, addonapi.ActRingStop), addonapi.CodeNotFound)

	// Once something else is up, the old seq ends nothing, confirmed as it was.
	if err := c.PanelKept(ctx(t), again.Seq); err != nil {
		t.Fatal(err)
	}
	r.s.PanelKeep("meals", []addonapi.KeptItem{alarmUp[0], {What: addonapi.KeepVoice}})
	more := nextKeep(t, c)
	wantCode(t, c.PanelAct(ctx(t), again.Seq, addonapi.ActRingStop), addonapi.CodeNotFound)
	wantCode(t, c.PanelAct(ctx(t), more.Seq, addonapi.ActRingStop), addonapi.CodeNotFound)
	if err := c.PanelKept(ctx(t), more.Seq); err != nil {
		t.Fatal(err)
	}
	// The seq of what was up before stays dead once the newer one is confirmed too.
	wantCode(t, c.PanelAct(ctx(t), again.Seq, addonapi.ActRingStop), addonapi.CodeNotFound)
	if err := c.PanelAct(ctx(t), more.Seq, addonapi.ActVoiceStop); err != nil {
		t.Fatal(err)
	}
	actedSince()
}

// Nobody but the home view that has the panel ends anything: not another add-on with the capability, not
// one without it, and not the view once the device has the panel back.
func TestPanelActOnlyTheView(t *testing.T) {
	r, c := keepRig(t, addonapi.KeepAlarm)
	actedSince()
	r.s.PanelKeep("meals", alarmUp)
	k := nextKeep(t, c)
	if err := c.PanelKept(ctx(t), k.Seq); err != nil {
		t.Fatal(err)
	}

	dial := func(id string, caps []string) *addonapi.Client {
		g := everything(r.dir)
		g.ID, g.Caps, g.Keeps = id, caps, []string{addonapi.KeepAlarm}
		path, err := r.s.Open(g)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.s.Close(id) })
		other, err := addonapi.Dial(ctx(t), path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { other.Close() })
		return other
	}
	wantCode(t, dial("other", addonapi.Capabilities).PanelAct(ctx(t), k.Seq, addonapi.ActRingStop), addonapi.CodeDenied)
	wantCode(t, dial("plain", []string{addonapi.CapScreen}).PanelAct(ctx(t), k.Seq, addonapi.ActRingStop), addonapi.CodeDenied)

	r.s.ReleasePanel("meals", addonapi.PanelReasonDevice)
	wantCode(t, c.PanelAct(ctx(t), k.Seq, addonapi.ActRingStop), addonapi.CodeDenied)
}
