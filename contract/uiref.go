package contract

import (
	"fmt"
	"strconv"
	"strings"
)

// IndexedUINode is a meaningful node from UIHierarchy paired with its stable
// short ref ("e1", "e2", ...) and depth in the filtered hierarchy.
type IndexedUINode struct {
	Ref      string
	RawIndex int
	Node     UINode
	Depth    int
}

func isInterestingNode(n UINode) bool {
	if n.Package == "com.android.systemui" {
		return false
	}
	if n.W <= 0 || n.H <= 0 {
		return false
	}
	if n.Text != "" || n.Description != "" || n.ResourceID != "" {
		return true
	}
	if n.Clickable || n.Scrollable || n.LongClickable || n.Focused || n.Checked || n.Selected || n.Password {
		return true
	}
	return strings.Contains(n.Class, "WebView") || strings.Contains(n.Class, "EditText")
}

// CompactUINodes filters UIHierarchy to meaningful nodes and assigns 1-based
// "e<N>" refs in deterministic depth-first order.
func CompactUINodes(h UIHierarchy) []IndexedUINode {
	depths := make([]int, len(h.Nodes))
	kept := make([]bool, len(h.Nodes))
	var out []IndexedUINode
	for i, n := range h.Nodes {
		d := 0
		for p := n.Parent; p >= 0 && p < i; p = h.Nodes[p].Parent {
			if kept[p] {
				d = depths[p] + 1
				break
			}
		}
		depths[i] = d
		if !isInterestingNode(n) {
			continue
		}
		kept[i] = true
		out = append(out, IndexedUINode{
			Ref:      "e" + strconv.Itoa(len(out)+1),
			RawIndex: i,
			Node:     n,
			Depth:    d,
		})
	}
	return out
}

// ResolveUIRef finds ref ("e12") inside a UIHierarchy's compacted node list.
func ResolveUIRef(h UIHierarchy, ref string) (IndexedUINode, bool) {
	ref = strings.TrimSpace(ref)
	for _, n := range CompactUINodes(h) {
		if n.Ref == ref {
			return n, true
		}
	}
	return IndexedUINode{}, false
}

// NodeCenter returns the clickable center pixel of a UINode.
func NodeCenter(n UINode) (int, int) {
	return n.X + max(1, n.W)/2, n.Y + max(1, n.H)/2
}

// SameNodeIdentity reports whether two UINodes look like the same control
// across consecutive UI dumps.
func SameNodeIdentity(a, b UINode) bool {
	if a.ResourceID != "" && a.ResourceID == b.ResourceID && a.Class == b.Class && a.Text == b.Text {
		return true
	}
	if a.Description != "" && a.Description == b.Description && a.Class == b.Class {
		return true
	}
	return a.Text != "" && a.Text == b.Text && a.Class == b.Class && a.Package == b.Package
}

// FindRefInHierarchy locates an indexed node matching a previously resolved
// node from an older generation, or returns a clear error if stale.
func FindRefInHierarchy(cached UIHierarchy, live UIHierarchy, ref string, expectedGen int64) (IndexedUINode, error) {
	prev, okPrev := ResolveUIRef(cached, ref)
	if expectedGen > 0 && cached.Generation == expectedGen && okPrev {
		return prev, nil
	}
	if target, ok := ResolveUIRef(live, ref); ok {
		if !okPrev || SameNodeIdentity(prev.Node, target.Node) {
			return target, nil
		}
		for _, cand := range CompactUINodes(live) {
			if SameNodeIdentity(prev.Node, cand.Node) {
				return cand, nil
			}
		}
		return IndexedUINode{}, fmt.Errorf("%w: element %s is stale on the updated screen; refresh ui.tree", ErrBusy, ref)
	}
	if okPrev {
		for _, cand := range CompactUINodes(live) {
			if SameNodeIdentity(prev.Node, cand.Node) {
				return cand, nil
			}
		}
	}
	return IndexedUINode{}, fmt.Errorf("%w: element %s not found; refresh ui.tree", ErrNotFound, ref)
}

// ResolveUITarget matches an element inside h using ID, Desc, or Text filters.
// Exact matches win over substrings, and clickable elements win ties.
func ResolveUITarget(h UIHierarchy, target ActTarget) (IndexedUINode, error) {
	nodes := CompactUINodes(h)
	matchID := func(n UINode) bool {
		return n.ResourceID == target.ID || strings.HasSuffix(n.ResourceID, ":id/"+target.ID)
	}
	pickBest := func(pred func(UINode) bool) (IndexedUINode, bool) {
		var fallback IndexedUINode
		var hasFallback bool
		for _, it := range nodes {
			if !pred(it.Node) {
				continue
			}
			if it.Node.Clickable || it.Node.LongClickable {
				return it, true
			}
			if !hasFallback {
				fallback, hasFallback = it, true
			}
		}
		return fallback, hasFallback
	}

	if target.ID != "" {
		if it, ok := pickBest(matchID); ok {
			return it, nil
		}
		return IndexedUINode{}, fmt.Errorf("%w: element with id %q not found on %s/%s", ErrNotFound, target.ID, h.Package, h.Activity)
	}
	if target.Desc != "" {
		if it, ok := pickBest(func(n UINode) bool { return strings.EqualFold(n.Description, target.Desc) }); ok {
			return it, nil
		}
		q := strings.ToLower(target.Desc)
		if it, ok := pickBest(func(n UINode) bool { return strings.Contains(strings.ToLower(n.Description), q) }); ok {
			return it, nil
		}
		return IndexedUINode{}, fmt.Errorf("%w: element with desc %q not found on %s/%s", ErrNotFound, target.Desc, h.Package, h.Activity)
	}
	if target.Text != "" {
		if it, ok := pickBest(func(n UINode) bool {
			return strings.EqualFold(n.Text, target.Text) || strings.EqualFold(n.Description, target.Text)
		}); ok {
			return it, nil
		}
		q := strings.ToLower(target.Text)
		if it, ok := pickBest(func(n UINode) bool {
			return strings.Contains(strings.ToLower(n.Text), q) || strings.Contains(strings.ToLower(n.Description), q)
		}); ok {
			return it, nil
		}
		return IndexedUINode{}, fmt.Errorf("%w: element with text %q not found on %s/%s", ErrNotFound, target.Text, h.Package, h.Activity)
	}
	return IndexedUINode{}, fmt.Errorf("%w: target needs ref, [x,y], or {text|id|desc}", ErrInvalid)
}
