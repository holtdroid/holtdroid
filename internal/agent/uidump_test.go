package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/internal/contract"
)

const sampleDump = `UI hierchary dumped to: /data/local/tmp/holtdroid-ui-x.xml
<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation="1"><node index="0" text="" resource-id="" class="android.widget.FrameLayout" package="com.example.shop" content-desc="" clickable="false" bounds="[0,0][2400,1080]"><node index="0" text="" resource-id="com.example.shop:id/toolbar" class="android.view.ViewGroup" package="com.example.shop" content-desc="" clickable="false" bounds="[0,63][2400,210]"><node index="0" text="Cart   (2)" resource-id="" class="android.widget.TextView" package="com.example.shop" content-desc="" clickable="false" bounds="[48,100][400,180]" /></node><node index="1" text="" resource-id="pay" class="android.widget.Button" package="com.example.shop" content-desc="Pay now" clickable="true" bounds="[1800,900][2352,1032]" /></node></hierarchy>`

type dumpDevice struct {
	out string
	err error
}

func (d *dumpDevice) Shell(context.Context, string) (string, error) { return d.out, d.err }

func TestDumpUI(t *testing.T) {
	h, err := dumpUI(t.Context(), &dumpDevice{out: sampleDump})
	if err != nil {
		t.Fatal(err)
	}
	want := []contract.UINode{
		{Parent: -1, Class: "android.widget.FrameLayout", Package: "com.example.shop", W: 2400, H: 1080},
		{Parent: 0, Class: "android.view.ViewGroup", ResourceID: "com.example.shop:id/toolbar", Package: "com.example.shop", Y: 63, W: 2400, H: 147},
		{Parent: 1, Class: "android.widget.TextView", Text: "Cart (2)", Package: "com.example.shop", X: 48, Y: 100, W: 352, H: 80},
		{Parent: 0, Index: 1, Class: "android.widget.Button", ResourceID: "pay", Description: "Pay now", Package: "com.example.shop", Clickable: true, X: 1800, Y: 900, W: 552, H: 132},
	}
	if h.Rotation != 1 || len(h.Nodes) != len(want) {
		t.Fatalf("got %+v", h)
	}
	for i := range want {
		if h.Nodes[i] != want[i] {
			t.Errorf("node %d = %+v, want %+v", i, h.Nodes[i], want[i])
		}
	}
}

func TestDumpUIFails(t *testing.T) {
	for _, tc := range []struct {
		name string
		dev  *dumpDevice
		msg  string
	}{
		{"idle", &dumpDevice{out: "ERROR: could not get idle state.\n"}, "could not get idle state"},
		{"adb", &dumpDevice{err: errors.New("adb shell: device offline")}, "device offline"},
		{"empty", &dumpDevice{out: `<hierarchy rotation="0"></hierarchy>`}, "no views"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := dumpUI(t.Context(), tc.dev)
			if !errors.Is(err, contract.ErrBusy) || !strings.Contains(err.Error(), tc.msg) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestDeviceInput(t *testing.T) {
	dev := &nativeTestDevice{}
	a := &Agent{dev: dev}
	for _, tc := range []struct {
		in   contract.DeviceInput
		want string
	}{
		{contract.DeviceInput{Kind: contract.InputTap, X: 100, Y: 250}, "input tap 100 250"},
		{contract.DeviceInput{Kind: contract.InputLongPress, X: 10, Y: 20}, "input swipe 10 20 10 20 600"},
		{contract.DeviceInput{Kind: contract.InputSwipe, X: 10, Y: 500, X2: 10, Y2: 100, DurationMS: 250}, "input swipe 10 500 10 100 250"},
		{contract.DeviceInput{Kind: contract.InputText, Text: "hello world"}, "input text 'hello%sworld'"},
		{contract.DeviceInput{Kind: contract.InputKey, Key: "enter"}, "input keyevent KEYCODE_ENTER"},
		{contract.DeviceInput{Kind: contract.InputKey, Key: "66"}, "input keyevent 66"},
	} {
		dev.shells = nil
		if err := a.DeviceInput(t.Context(), tc.in); err != nil {
			t.Fatalf("%+v: %v", tc.in, err)
		}
		if len(dev.shells) != 1 || dev.shells[0] != tc.want {
			t.Fatalf("%+v: got %v, want %q", tc.in, dev.shells, tc.want)
		}
	}
	if err := a.DeviceInput(t.Context(), contract.DeviceInput{Kind: contract.InputKey, Key: "ENTER; rm -rf /"}); !errors.Is(err, contract.ErrInvalid) {
		t.Fatalf("unsafe key = %v", err)
	}
}

type flakyDumpDevice struct {
	nativeTestDevice
	outs []string
	i    int
}

func (d *flakyDumpDevice) Shell(context.Context, string) (string, error) {
	if d.i >= len(d.outs) {
		return d.outs[len(d.outs)-1], nil
	}
	out := d.outs[d.i]
	d.i++
	return out, nil
}

func TestUIHierarchyRetriesBusyDump(t *testing.T) {
	dev := &flakyDumpDevice{outs: []string{
		"ERROR: null root node returned by UiTestAutomationBridge.",
		sampleDump,
	}}
	a := &Agent{dev: dev}
	h, err := a.UIHierarchy(t.Context())
	if err != nil {
		t.Fatalf("UIHierarchy failed after transient busy dump: %v", err)
	}
	if len(h.Nodes) == 0 || dev.i != 2 {
		t.Fatalf("expected 2 dump attempts, got %d (%d nodes)", dev.i, len(h.Nodes))
	}
}

func TestDeviceActTextTargetAndDiffShot(t *testing.T) {
	dev := &flakyDumpDevice{outs: []string{
		"ERROR: could not get idle state.",
		sampleDump,
	}}
	a := &Agent{dev: dev}
	if err := a.execWait(t.Context(), contract.ActWait{Text: "Cart", TimeoutMS: 3000}); err != nil {
		t.Fatalf("execWait failed after transient busy: %v", err)
	}
	h, err := a.UIHierarchy(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	node, err := contract.ResolveUITarget(h, contract.ActTarget{Desc: "Pay now"})
	if err != nil || node.Node.ResourceID != "pay" {
		t.Fatalf("ResolveUITarget(desc) = %+v, %v", node, err)
	}
}
