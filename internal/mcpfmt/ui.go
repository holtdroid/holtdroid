// Package mcpfmt formats Android UI trees, diffs, WebView AX trees and Appium
// selector candidates concisely for MCP tools.
package mcpfmt

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/holtdroid/holtdroid/internal/contract"
)

type FormattedUI struct {
	Header string
	Lines  []string
	Text   string
	Total  int
	Shown  int
}

var classAliases = map[string]string{
	"Button":               "btn",
	"ImageButton":          "imgbtn",
	"TextView":             "txt",
	"EditText":             "edit",
	"CheckBox":             "chk",
	"Switch":               "sw",
	"SwitchCompat":         "sw",
	"RadioButton":          "radio",
	"ImageView":            "img",
	"WebView":              "wv",
	"RecyclerView":         "list",
	"ListView":             "list",
	"ScrollView":           "scroll",
	"HorizontalScrollView": "hscroll",
	"LinearLayout":         "row",
	"FrameLayout":          "box",
	"RelativeLayout":       "box",
	"ConstraintLayout":     "box",
	"ViewGroup":            "grp",
	"View":                 "view",
	"ProgressBar":          "prog",
	"TabLayout":            "tabs",
	"BottomNavigationView": "nav",
	"FloatingActionButton": "fab",
	"AutoCompleteTextView": "edit",
	"MaterialButton":       "btn",
	"AppCompatButton":      "btn",
	"AppCompatEditText":    "edit",
	"AppCompatTextView":    "txt",
	"AppCompatImageView":   "img",
	"AppCompatCheckBox":    "chk",
	"TextInputEditText":    "edit",
	"TextInputLayout":      "field",
	"androidx.compose.ui.platform.ComposeView": "compose",
}

func shortClass(cls string) string {
	if a, ok := classAliases[cls]; ok {
		return a
	}
	if _, base, ok := strings.CutLast(cls, "."); ok {
		if a, ok := classAliases[base]; ok {
			return a
		}
		return base
	}
	return cmp.Or(cls, "node")
}

func shortID(id, pkg string) string {
	if pkg != "" {
		if trimmed, ok := strings.CutPrefix(id, pkg+":id/"); ok {
			return trimmed
		}
	}
	if _, after, ok := strings.Cut(id, ":id/"); ok {
		return after
	}
	return id
}

func cleanText(s string, maxRunes int) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(strings.TrimSpace(s))
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(r[:maxRunes-1]) + "…"
}

func formatNodeLine(h contract.UIHierarchy, item contract.IndexedUINode) string {
	n := item.Node
	var b strings.Builder
	b.WriteString(strings.Repeat("  ", min(item.Depth, 8)))
	fmt.Fprintf(&b, "[%s] %s", item.Ref, shortClass(n.Class))
	if n.ResourceID != "" {
		fmt.Fprintf(&b, " id=%s", cleanText(shortID(n.ResourceID, cmp.Or(n.Package, h.Package)), 48))
	}
	if n.Text != "" {
		fmt.Fprintf(&b, " %q", cleanText(n.Text, 120))
	}
	if n.Description != "" && n.Description != n.Text {
		fmt.Fprintf(&b, " desc=%q", cleanText(n.Description, 80))
	}
	var flags []string
	if n.Clickable {
		flags = append(flags, "click")
	}
	if n.Scrollable {
		flags = append(flags, "scroll")
	}
	if n.Focused {
		flags = append(flags, "focus")
	}
	if n.Checked {
		flags = append(flags, "checked")
	}
	if n.Selected {
		flags = append(flags, "sel")
	}
	if n.Password {
		flags = append(flags, "pwd")
	}
	if !n.Enabled {
		flags = append(flags, "disabled")
	}
	if len(flags) > 0 {
		fmt.Fprintf(&b, " (%s)", strings.Join(flags, ","))
	}
	return b.String()
}

// FormatUI converts a UIHierarchy into compact indented lines with element refs.
func FormatUI(h contract.UIHierarchy, find string, maxNodes int) FormattedUI {
	if maxNodes <= 0 {
		maxNodes = 150
	}
	nodes := contract.CompactUINodes(h)
	header := fmt.Sprintf("%s/%s · rot=%d · gen=%d · nodes=%d/%d",
		cmp.Or(h.Package, "-"), cmp.Or(h.Activity, "-"), h.Rotation, h.Generation, len(nodes), len(h.Nodes))

	selected := nodes
	find = strings.ToLower(strings.TrimSpace(find))
	if find != "" {
		keepRaw := map[int]bool{}
		for _, it := range nodes {
			hay := strings.ToLower(it.Node.Text + " " + it.Node.Description + " " + it.Node.ResourceID + " " + it.Node.Class)
			if !strings.Contains(hay, find) {
				continue
			}
			keepRaw[it.RawIndex] = true
			for p := it.Node.Parent; p >= 0 && p < len(h.Nodes); p = h.Nodes[p].Parent {
				keepRaw[p] = true
			}
		}
		selected = selected[:0:0]
		for _, it := range nodes {
			if keepRaw[it.RawIndex] {
				selected = append(selected, it)
			}
		}
	}

	truncated := false
	if len(selected) > maxNodes {
		selected = selected[:maxNodes]
		truncated = true
	}
	lines := make([]string, 0, len(selected))
	for _, it := range selected {
		lines = append(lines, formatNodeLine(h, it))
	}
	var b strings.Builder
	b.WriteString(header)
	if len(lines) == 0 {
		b.WriteString("\n(no matching interactive/labeled nodes; pass ui.shot if screen uses custom drawing)")
	} else {
		for _, l := range lines {
			b.WriteByte('\n')
			b.WriteString(l)
		}
		if truncated {
			fmt.Fprintf(&b, "\n... [%d more nodes; use find or increase maxNodes]", len(nodes)-len(lines))
		}
	}
	return FormattedUI{Header: header, Lines: lines, Text: b.String(), Total: len(nodes), Shown: len(lines)}
}

// DiffUI returns a concise +/- diff between two UI snapshots, or falls back
// to the full formatted screen when more than half of the screen changed.
func DiffUI(before, after FormattedUI) string {
	bSet := map[string]int{}
	for _, l := range before.Lines {
		bSet[l]++
	}
	aSet := map[string]int{}
	for _, l := range after.Lines {
		aSet[l]++
	}
	var removed, added []string
	for _, l := range before.Lines {
		if aSet[l] > 0 {
			aSet[l]--
		} else {
			removed = append(removed, "- "+strings.TrimSpace(l))
		}
	}
	bCheck := map[string]int{}
	for _, l := range before.Lines {
		bCheck[l]++
	}
	for _, l := range after.Lines {
		if bCheck[l] > 0 {
			bCheck[l]--
		} else {
			added = append(added, "+ "+strings.TrimSpace(l))
		}
	}

	bScreen, _, _ := strings.Cut(before.Header, " · ")
	aScreen, _, _ := strings.Cut(after.Header, " · ")
	if len(removed) == 0 && len(added) == 0 && bScreen == aScreen {
		return "no visible UI change (" + after.Header + ")"
	}
	if bScreen != aScreen || (len(before.Lines) > 0 && (len(removed)+len(added)) > len(before.Lines)) {
		prefix := ""
		if bScreen != aScreen {
			prefix = fmt.Sprintf("screen: %s -> %s\n", bScreen, aScreen)
		}
		return prefix + after.Text
	}
	var out strings.Builder
	out.WriteString(after.Header)
	for _, r := range removed {
		out.WriteByte('\n')
		out.WriteString(r)
	}
	for _, a := range added {
		out.WriteByte('\n')
		out.WriteString(a)
	}
	return out.String()
}

type SelectorQuery struct {
	Ref      string
	ID       string
	Text     string
	Desc     string
	Strategy string
	Selector string
}

type SelectorCandidate struct {
	Strategy string
	Value    string
	Matches  int
	Appium   string
	Selenide string
}

// EvalSelectors inspects an element or custom locator against UIHierarchy and
// ranks Appium/Selenide selector candidates by stability and uniqueness.
func EvalSelectors(h contract.UIHierarchy, q SelectorQuery) (string, error) {
	if q.Selector != "" {
		matches := matchSelector(h, q.Strategy, q.Selector)
		var b strings.Builder
		fmt.Fprintf(&b, "selector %q (%s): %d match(es) on %s/%s\n",
			q.Selector, cmp.Or(q.Strategy, "auto"), len(matches), cmp.Or(h.Package, "-"), cmp.Or(h.Activity, "-"))
		for _, it := range matches[:min(len(matches), 5)] {
			b.WriteString(formatNodeLine(h, it) + "\n")
		}
		return strings.TrimRight(b.String(), "\n"), nil
	}

	target, err := pickSelectorTarget(h, q)
	if err != nil {
		return "", err
	}
	cands := buildCandidates(h, target.Node)
	var b strings.Builder
	fmt.Fprintf(&b, "target %s on %s/%s:\n", strings.TrimSpace(formatNodeLine(h, target)), cmp.Or(h.Package, "-"), cmp.Or(h.Activity, "-"))
	for _, c := range cands {
		uniq := "unique"
		if c.Matches > 1 {
			uniq = fmt.Sprintf("%d matches", c.Matches)
		}
		fmt.Fprintf(&b, "- %-20s [%s] %q\n  Appium:   %s\n  Selenide: %s\n",
			c.Strategy, uniq, c.Value, c.Appium, c.Selenide)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func pickSelectorTarget(h contract.UIHierarchy, q SelectorQuery) (contract.IndexedUINode, error) {
	nodes := contract.CompactUINodes(h)
	if q.Ref != "" {
		if n, ok := contract.ResolveUIRef(h, q.Ref); ok {
			return n, nil
		}
		return contract.IndexedUINode{}, fmt.Errorf("%w: element %s not found; refresh ui.tree", contract.ErrNotFound, q.Ref)
	}
	for _, it := range nodes {
		if q.ID != "" && (it.Node.ResourceID == q.ID || shortID(it.Node.ResourceID, h.Package) == q.ID) {
			return it, nil
		}
		if q.Text != "" && strings.EqualFold(it.Node.Text, q.Text) {
			return it, nil
		}
		if q.Desc != "" && strings.EqualFold(it.Node.Description, q.Desc) {
			return it, nil
		}
	}
	for _, it := range nodes {
		if q.Text != "" && strings.Contains(strings.ToLower(it.Node.Text), strings.ToLower(q.Text)) {
			return it, nil
		}
		if q.Desc != "" && strings.Contains(strings.ToLower(it.Node.Description), strings.ToLower(q.Desc)) {
			return it, nil
		}
	}
	return contract.IndexedUINode{}, fmt.Errorf("%w: no element matched selector query", contract.ErrNotFound)
}

func buildCandidates(h contract.UIHierarchy, n contract.UINode) []SelectorCandidate {
	var out []SelectorCandidate
	if n.ResourceID != "" {
		cnt := len(matchSelector(h, "id", n.ResourceID))
		out = append(out, SelectorCandidate{
			Strategy: "id",
			Value:    n.ResourceID,
			Matches:  cnt,
			Appium:   fmt.Sprintf("driver.findElement(AppiumBy.id(%s))", strconv.Quote(n.ResourceID)),
			Selenide: fmt.Sprintf("$(AppiumBy.id(%s))", strconv.Quote(n.ResourceID)),
		})
	}
	if n.Description != "" {
		cnt := len(matchSelector(h, "accessibility id", n.Description))
		out = append(out, SelectorCandidate{
			Strategy: "accessibility id",
			Value:    n.Description,
			Matches:  cnt,
			Appium:   fmt.Sprintf("driver.findElement(AppiumBy.accessibilityId(%s))", strconv.Quote(n.Description)),
			Selenide: fmt.Sprintf("$(AppiumBy.accessibilityId(%s))", strconv.Quote(n.Description)),
		})
	}
	if n.Text != "" {
		ua := fmt.Sprintf(`new UiSelector().text(%s)`, strconv.Quote(n.Text))
		if n.Class != "" {
			ua = fmt.Sprintf(`new UiSelector().className(%s).text(%s)`, strconv.Quote(n.Class), strconv.Quote(n.Text))
		}
		cnt := len(matchSelector(h, "-android uiautomator", ua))
		out = append(out, SelectorCandidate{
			Strategy: "-android uiautomator",
			Value:    ua,
			Matches:  cnt,
			Appium:   fmt.Sprintf("driver.findElement(AppiumBy.androidUIAutomator(%s))", strconv.Quote(ua)),
			Selenide: fmt.Sprintf("$(AppiumBy.androidUIAutomator(%s))", strconv.Quote(ua)),
		})
	}
	xp := buildXPath(n)
	out = append(out, SelectorCandidate{
		Strategy: "xpath",
		Value:    xp,
		Matches:  len(matchSelector(h, "xpath", xp)),
		Appium:   fmt.Sprintf("driver.findElement(By.xpath(%s))", strconv.Quote(xp)),
		Selenide: fmt.Sprintf("$(By.xpath(%s))", strconv.Quote(xp)),
	})
	slices.SortStableFunc(out, func(a, b SelectorCandidate) int {
		if (a.Matches == 1) != (b.Matches == 1) {
			if a.Matches == 1 {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Matches, b.Matches)
	})
	return out
}

func buildXPath(n contract.UINode) string {
	cls := cmp.Or(n.Class, "*")
	switch {
	case n.ResourceID != "":
		return fmt.Sprintf(`//%s[@resource-id=%s]`, cls, xpathQuote(n.ResourceID))
	case n.Description != "":
		return fmt.Sprintf(`//%s[@content-desc=%s]`, cls, xpathQuote(n.Description))
	case n.Text != "":
		return fmt.Sprintf(`//%s[@text=%s]`, cls, xpathQuote(n.Text))
	default:
		return "//" + cls
	}
}

func xpathQuote(s string) string {
	if !strings.Contains(s, `"`) {
		return `"` + s + `"`
	}
	return `'` + strings.ReplaceAll(s, `'`, "") + `'`
}

func matchSelector(h contract.UIHierarchy, strategy, value string) []contract.IndexedUINode {
	nodes := contract.CompactUINodes(h)
	var out []contract.IndexedUINode
	for _, it := range nodes {
		if nodeMatches(it.Node, h.Package, strings.ToLower(strings.TrimSpace(strategy)), value) {
			out = append(out, it)
		}
	}
	return out
}

func nodeMatches(n contract.UINode, pkg, strategy, value string) bool {
	switch strategy {
	case "id":
		return n.ResourceID == value || shortID(n.ResourceID, pkg) == value
	case "accessibility id", "accessibility_id":
		return n.Description == value
	case "class name", "class":
		return n.Class == value
	case "text":
		return n.Text == value
	case "-android uiautomator", "android uiautomator":
		if strings.Contains(value, ".text(") && n.Text != "" && strings.Contains(value, strconv.Quote(n.Text)) {
			return !strings.Contains(value, ".className(") || strings.Contains(value, strconv.Quote(n.Class))
		}
		if strings.Contains(value, ".resourceId(") && n.ResourceID != "" && strings.Contains(value, strconv.Quote(n.ResourceID)) {
			return true
		}
		if strings.Contains(value, ".description(") && n.Description != "" && strings.Contains(value, strconv.Quote(n.Description)) {
			return true
		}
		return false
	case "xpath":
		return simpleXPathMatch(n, value)
	default:
		return n.ResourceID == value || n.Description == value || n.Text == value
	}
}

func simpleXPathMatch(n contract.UINode, expr string) bool {
	cls := ""
	if rest, ok := strings.CutPrefix(expr, "//"); ok {
		if i := strings.IndexByte(rest, '['); i >= 0 {
			cls = rest[:i]
			rest = rest[i:]
		} else {
			cls = rest
			rest = ""
		}
		if cls != "" && cls != "*" && n.Class != cls {
			return false
		}
		if rest == "" {
			return true
		}
		for _, attr := range [][2]string{
			{"@resource-id=", n.ResourceID},
			{"@content-desc=", n.Description},
			{"@text=", n.Text},
		} {
			if strings.Contains(rest, attr[0]+xpathQuote(attr[1])) && attr[1] != "" {
				return true
			}
		}
	}
	return false
}
