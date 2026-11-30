package agent

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func (a *Agent) SystemBars(ctx context.Context) (contract.SystemBars, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := a.dev.Shell(ctx, `dumpsys window | grep -E 'mDisplayFrame=|InsetsSource |^ *Display: mDisplayId='`)
	if err != nil && out == "" {
		return contract.SystemBars{}, fmt.Errorf("%w: reading the window manager: %w", contract.ErrBusy, err)
	}
	return parseSystemBars(out), nil
}

var (
	displayID    = regexp.MustCompile(`^\s*Display: mDisplayId=(\d+)`)
	displayFrame = regexp.MustCompile(`mDisplayFrame=Rect\((-?\d+), (-?\d+) - (-?\d+), (-?\d+)\)`)
	insetsSource = regexp.MustCompile(`InsetsSource .*?type=(statusBars|navigationBars|ITYPE_STATUS_BAR|ITYPE_NAVIGATION_BAR) frame=\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\] visible=true`)
)

func parseSystemBars(out string) contract.SystemBars {
	res := contract.SystemBars{Displays: []contract.DisplayBars{}}
	var cur *contract.DisplayBars
	seen := map[*contract.DisplayBars]bool{}
	var order []*contract.DisplayBars
	id := -1
	for line := range strings.Lines(out) {
		if m := displayID.FindStringSubmatch(line); m != nil {
			id = atoi(m[1])
			cur = nil
			continue
		}
		if m := displayFrame.FindStringSubmatch(line); m != nil {
			w, h := atoi(m[3])-atoi(m[1]), atoi(m[4])-atoi(m[2])
			if w <= 0 || h <= 0 || cur != nil {
				continue
			}
			cur = &contract.DisplayBars{ID: id, Width: w, Height: h}
			if id == 0 {
				order = append([]*contract.DisplayBars{cur}, order...)
			} else {
				order = append(order, cur)
			}
			continue
		}
		m := insetsSource.FindStringSubmatch(line)
		if m == nil || cur == nil {
			continue
		}
		x0, y0, x1, y1 := atoi(m[2]), atoi(m[3]), atoi(m[4]), atoi(m[5])
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		seen[cur] = true
		full := x0 <= 0 && x1 >= cur.Width
		tall := y0 <= 0 && y1 >= cur.Height
		switch {
		case full && y0 <= 0 && y1 < cur.Height:
			cur.Top = max(cur.Top, y1)
		case full && y1 >= cur.Height && y0 > 0:
			cur.Bottom = max(cur.Bottom, cur.Height-y0)
		case tall && x0 <= 0 && x1 < cur.Width:
			cur.Left = max(cur.Left, x1)
		case tall && x1 >= cur.Width && x0 > 0:
			cur.Right = max(cur.Right, cur.Width-x0)
		}
	}
	for _, d := range order {
		if seen[d] {
			res.Displays = append(res.Displays, *d)
		}
	}
	return res
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
