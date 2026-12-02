package mcpfmt

import (
	"cmp"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/holtdroid/holtdroid/internal/contract"
)

// FormatAXTree formats CDPResponse accessibility nodes cleanly with w<id> refs.
func FormatAXTree(resp contract.CDPResponse, find string, maxNodes int) string {
	if maxNodes <= 0 {
		maxNodes = 150
	}
	header := fmt.Sprintf("target=%s (%s) url=%s title=%q nodes=%d",
		resp.Target.ID, cmp.Or(resp.Target.Socket, "-"), cmp.Or(resp.URL, resp.Target.URL),
		cleanText(cmp.Or(resp.Title, resp.Target.Title), 60), len(resp.AXNodes))
	find = strings.ToLower(strings.TrimSpace(find))

	var b strings.Builder
	b.WriteString(header)
	shown := 0
	for _, n := range resp.AXNodes {
		line := formatAXNode(n)
		if find != "" && !strings.Contains(strings.ToLower(line), find) {
			continue
		}
		b.WriteByte('\n')
		b.WriteString(line)
		shown++
		if shown >= maxNodes {
			if len(resp.AXNodes) > shown {
				fmt.Fprintf(&b, "\n... [%d more nodes; use find to filter]", len(resp.AXNodes)-shown)
			}
			break
		}
	}
	if shown == 0 {
		b.WriteString("\n(no matching AX nodes; try web.find, web.text, or web.run eval)")
	}
	return b.String()
}

// DiffAXTree returns a concise +/- diff between two WebView AX snapshots, or
// falls back to full FormatAXTree when the page or majority of nodes changed.
func DiffAXTree(before, after contract.CDPResponse) string {
	bLines := make([]string, 0, len(before.AXNodes))
	for _, n := range before.AXNodes {
		bLines = append(bLines, formatAXNode(n))
	}
	aLines := make([]string, 0, len(after.AXNodes))
	for _, n := range after.AXNodes {
		aLines = append(aLines, formatAXNode(n))
	}

	bSet := map[string]int{}
	for _, l := range bLines {
		bSet[l]++
	}
	aSet := map[string]int{}
	for _, l := range aLines {
		aSet[l]++
	}
	var removed, added []string
	for _, l := range bLines {
		if aSet[l] > 0 {
			aSet[l]--
		} else {
			removed = append(removed, "- "+strings.TrimSpace(l))
		}
	}
	bCheck := map[string]int{}
	for _, l := range bLines {
		bCheck[l]++
	}
	for _, l := range aLines {
		if bCheck[l] > 0 {
			bCheck[l]--
		} else {
			added = append(added, "+ "+strings.TrimSpace(l))
		}
	}

	header := fmt.Sprintf("target=%s url=%s title=%q nodes=%d",
		after.Target.ID, cmp.Or(after.URL, after.Target.URL),
		cleanText(cmp.Or(after.Title, after.Target.Title), 60), len(after.AXNodes))
	if len(removed) == 0 && len(added) == 0 && before.URL == after.URL {
		return "no visible DOM change (" + header + ")"
	}
	if before.URL != after.URL || (len(bLines) > 0 && (len(removed)+len(added)) > len(bLines)) {
		prefix := ""
		if before.URL != after.URL && before.URL != "" {
			prefix = fmt.Sprintf("url: %s -> %s\n", before.URL, after.URL)
		}
		return prefix + FormatAXTree(after, "", 120)
	}
	var out strings.Builder
	out.WriteString(header)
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

// FormatWebFind formats matched DOM/AX nodes returned by web.find.
func FormatWebFind(resp contract.CDPResponse, query string) string {
	header := fmt.Sprintf("find %q on %s (%d match(es)):", query, cmp.Or(resp.URL, resp.Target.URL), len(resp.AXNodes))
	if len(resp.AXNodes) == 0 {
		return header + "\n(no matches)"
	}
	var b strings.Builder
	b.WriteString(header)
	for _, n := range resp.AXNodes {
		cp := n
		cp.Depth = 0
		b.WriteByte('\n')
		b.WriteString(formatAXNode(cp))
	}
	return b.String()
}

// FormatWebSelectors formats ranked CSS/XPath selector candidates for a WebView node.
func FormatWebSelectors(rawJSON string, resp contract.CDPResponse) string {
	var parsed struct {
		Error      string `json:"error"`
		Tag        string `json:"tag"`
		Text       string `json:"text"`
		Candidates []struct {
			Strategy string `json:"strategy"`
			Selector string `json:"selector"`
			Matches  int    `json:"matches"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return rawJSON
	}
	if parsed.Error != "" {
		return parsed.Error
	}
	var b strings.Builder
	fmt.Fprintf(&b, "web target <%s> %q on %s:\n", cmp.Or(parsed.Tag, "node"), cleanText(parsed.Text, 60), cmp.Or(resp.URL, resp.Target.URL))
	if len(parsed.Candidates) == 0 {
		b.WriteString("(no CSS/XPath candidates found)")
		return b.String()
	}
	for _, c := range parsed.Candidates {
		uniq := "unique"
		if c.Matches > 1 {
			uniq = fmt.Sprintf("%d matches", c.Matches)
		}
		var snippet string
		if c.Strategy == "xpath" {
			snippet = fmt.Sprintf("By.xpath(%s)", strconv.Quote(c.Selector))
		} else {
			snippet = fmt.Sprintf("By.cssSelector(%s)", strconv.Quote(c.Selector))
		}
		fmt.Fprintf(&b, "- %-5s [%s] %s\n  Selenium: %s\n", c.Strategy, uniq, c.Selector, snippet)
	}
	return strings.TrimRight(b.String(), "\n")
}

func formatAXNode(n contract.AXNode) string {
	var b strings.Builder
	b.WriteString(strings.Repeat("  ", min(n.Depth, 8)))
	if n.BackendDOMNodeID > 0 {
		fmt.Fprintf(&b, "[w%d] ", n.BackendDOMNodeID)
	}
	b.WriteString(cmp.Or(n.Role, "node"))
	if n.Tag != "" && !strings.EqualFold(n.Tag, n.Role) {
		fmt.Fprintf(&b, "<%s>", n.Tag)
	}
	if n.Name != "" {
		fmt.Fprintf(&b, " %q", cleanText(n.Name, 120))
	}
	if n.Value != "" {
		fmt.Fprintf(&b, " val=%q", cleanText(n.Value, 80))
	}
	if len(n.Attrs) > 0 {
		keys := make([]string, 0, len(n.Attrs))
		for k := range n.Attrs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, " %s=%q", k, cleanText(n.Attrs[k], 80))
		}
	}
	if n.Selector != "" {
		fmt.Fprintf(&b, " sel=%s", cleanText(n.Selector, 100))
	}
	var flags []string
	if n.Disabled {
		flags = append(flags, "disabled")
	}
	if n.Focused {
		flags = append(flags, "focused")
	}
	if n.Checked != "" && n.Checked != "false" {
		flags = append(flags, "checked="+n.Checked)
	}
	if n.Expanded {
		flags = append(flags, "expanded")
	}
	if len(flags) > 0 {
		fmt.Fprintf(&b, " (%s)", strings.Join(flags, ","))
	}
	return b.String()
}
