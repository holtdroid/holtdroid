package mcpfmt

import (
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func sampleHierarchy() contract.UIHierarchy {
	return contract.UIHierarchy{
		Rotation:   0,
		Generation: 3,
		Package:    "com.example.shop",
		Activity:   ".LoginActivity",
		Nodes: []contract.UINode{
			{Parent: -1, Class: "android.widget.FrameLayout", Package: "com.example.shop", Enabled: true, W: 1080, H: 2400},
			{Parent: 0, Class: "android.widget.LinearLayout", ResourceID: "com.example.shop:id/content", Package: "com.example.shop", Enabled: true, W: 1080, H: 2400},
			{Parent: 1, Class: "android.widget.TextView", ResourceID: "com.example.shop:id/title", Text: "Welcome", Package: "com.example.shop", Enabled: true, W: 900, H: 80},
			{Parent: 1, Class: "android.widget.Button", ResourceID: "com.example.shop:id/sign_in", Text: "Sign in", Description: "Sign in", Clickable: true, Enabled: true, W: 900, H: 120},
		},
	}
}

func TestFormatUIAndDiff(t *testing.T) {
	h := sampleHierarchy()
	f1 := FormatUI(h, "", 50)
	if !strings.Contains(f1.Text, "[e3] btn id=sign_in \"Sign in\" (click)") {
		t.Fatalf("unexpected FormatUI:\n%s", f1.Text)
	}

	filtered := FormatUI(h, "Sign in", 50)
	if !strings.Contains(filtered.Text, "id=content") || !strings.Contains(filtered.Text, "id=sign_in") || strings.Contains(filtered.Text, "Welcome") {
		t.Fatalf("unexpected find output:\n%s", filtered.Text)
	}

	h2 := sampleHierarchy()
	h2.Generation = 4
	h2.Nodes[2].Text = "Try again"
	f2 := FormatUI(h2, "", 50)
	diff := DiffUI(f1, f2)
	if !strings.Contains(diff, `- [e2] txt id=title "Welcome"`) || !strings.Contains(diff, `+ [e2] txt id=title "Try again"`) {
		t.Fatalf("unexpected diff:\n%s", diff)
	}
}

func TestEvalSelectors(t *testing.T) {
	h := sampleHierarchy()
	out, err := EvalSelectors(h, SelectorQuery{Ref: "e3"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `AppiumBy.id("com.example.shop:id/sign_in")`) ||
		!strings.Contains(out, `[unique]`) {
		t.Fatalf("unexpected selectors:\n%s", out)
	}
	check, err := EvalSelectors(h, SelectorQuery{Strategy: "accessibility id", Selector: "Sign in"})
	if err != nil || !strings.Contains(check, "1 match(es)") {
		t.Fatalf("unexpected custom selector check (%v):\n%s", err, check)
	}
}

func TestFormatAXTree(t *testing.T) {
	out := FormatAXTree(contract.CDPResponse{
		Target: contract.DevToolsTarget{ID: "p1", Socket: "wv"},
		URL:    "https://example.com",
		Title:  "Bet Slip",
		AXNodes: []contract.AXNode{
			{NodeID: "1", Role: "RootWebArea", Name: "Bet Slip", Depth: 0},
			{NodeID: "2", BackendDOMNodeID: 42, Role: "button", Name: "Place Bet", Depth: 1},
		},
	}, "", 50)
	if !strings.Contains(out, `[w42] button "Place Bet"`) {
		t.Fatalf("unexpected AX output:\n%s", out)
	}
}
