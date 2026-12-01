package mcpfmt

import (
	"cmp"
	"fmt"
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
		b.WriteString("\n(no matching AX nodes; try omitting find or calling web.run eval)")
	}
	return b.String()
}

func formatAXNode(n contract.AXNode) string {
	var b strings.Builder
	b.WriteString(strings.Repeat("  ", min(n.Depth, 8)))
	if n.BackendDOMNodeID > 0 {
		fmt.Fprintf(&b, "[w%d] ", n.BackendDOMNodeID)
	}
	b.WriteString(cmp.Or(n.Role, "node"))
	if n.Name != "" {
		fmt.Fprintf(&b, " %q", cleanText(n.Name, 120))
	}
	if n.Value != "" {
		fmt.Fprintf(&b, " val=%q", cleanText(n.Value, 80))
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
