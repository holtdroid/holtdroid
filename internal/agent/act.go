package agent

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
)

const maxADBOutputBytes = 64 << 10

func (a *Agent) ADBRun(ctx context.Context, req contract.ADBRunRequest) (contract.ADBRunResult, error) {
	if a.cfg.ADBShell == ShellOff {
		return contract.ADBRunResult{}, fmt.Errorf("%w: adb shell is disabled on this provider", contract.ErrInvalid)
	}
	cmd, err := contract.SanitizeADBShellCmd(req.Cmd)
	if err != nil {
		return contract.ADBRunResult{}, err
	}
	timeout := time.Duration(req.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out, err := a.dev.Shell(tctx, cmd)
	res := contract.ADBRunResult{Output: out}
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return res, err
		}
		res.ExitCode = ee.ExitCode()
		if _, after, ok := strings.Cut(err.Error(), ee.Error()+": "); ok {
			res.Output = after
		}
	}
	if len(res.Output) > maxADBOutputBytes {
		res.Output = res.Output[:maxADBOutputBytes]
		res.Truncated = true
	}
	return res, nil
}

func (a *Agent) ScreenshotScaled(ctx context.Context, opts contract.ScreenshotOptions) ([]byte, float64, string, error) {
	png, err := a.Screenshot(ctx)
	if err != nil {
		return nil, 0, "", err
	}
	return contract.EncodeScreenshot(png, opts)
}

func (a *Agent) OpenURL(ctx context.Context, link string) error {
	if strings.TrimSpace(link) == "" {
		return fmt.Errorf("%w: empty URL", contract.ErrInvalid)
	}
	return a.webdrv.openDeepLink(ctx, link, a.cfg.Package)
}

func (a *Agent) DeviceAct(ctx context.Context, req contract.DeviceActRequest) (contract.DeviceActResult, error) {
	a.acting.Add(1)
	defer a.acting.Add(-1)
	res := contract.DeviceActResult{OK: true}
	if len(req.Steps) == 0 {
		return res, fmt.Errorf("%w: steps must not be empty", contract.ErrInvalid)
	}
	observe := req.Observe
	if observe == "" {
		observe = "diff"
	}
	timeout := time.Duration(req.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var before *contract.UIHierarchy
	if prev, ok := a.lastUI(); ok {
		cp := prev
		before = &cp
	} else if h, err := a.settledUI(ctx, 5*time.Second); err == nil {
		before = &h
	}
	res.Before = before

	for i, step := range req.Steps {
		if err := a.execActStep(ctx, step); err != nil {
			res.OK = false
			res.FailedStep = i + 1
			res.Error = err.Error()
			return res, nil
		}
		res.Completed++
	}

	switch observe {
	case "none":
	case "shot":
		data, scale, _, err := a.ScreenshotScaled(ctx, contract.ScreenshotOptions{MaxSize: 1024, Format: "jpeg", Quality: 70})
		if err != nil {
			return res, err
		}
		res.Screenshot, res.Scale = data, scale
	case "tree", "diff":
		after, err := a.settledUI(ctx, 6*time.Second)
		if err != nil {
			return res, err
		}
		res.After = &after
	case "tree+shot", "diff+shot":
		after, err := a.settledUI(ctx, 6*time.Second)
		if err != nil {
			return res, err
		}
		res.After = &after
		data, scale, _, err := a.ScreenshotScaled(ctx, contract.ScreenshotOptions{MaxSize: 1024, Format: "jpeg", Quality: 70})
		if err != nil {
			return res, err
		}
		res.Screenshot, res.Scale = data, scale
	default:
		return res, fmt.Errorf("%w: unknown observe %q", contract.ErrInvalid, observe)
	}
	return res, nil
}

func (a *Agent) settledUI(ctx context.Context, wait time.Duration) (contract.UIHierarchy, error) {
	deadline := time.Now().Add(wait)
	for {
		h, err := a.uiHierarchyOnce(ctx)
		if err == nil || !errors.Is(err, contract.ErrBusy) || time.Now().After(deadline) || ctx.Err() != nil {
			return h, err
		}
		select {
		case <-ctx.Done():
			return contract.UIHierarchy{}, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (a *Agent) execActStep(ctx context.Context, step contract.DeviceActStep) error {
	switch {
	case step.Tap != nil:
		x, y, err := a.resolvePoint(ctx, *step.Tap)
		if err != nil {
			return err
		}
		return a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputTap, X: x, Y: y})
	case step.LongPress != nil:
		x, y, err := a.resolvePoint(ctx, *step.LongPress)
		if err != nil {
			return err
		}
		return a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputLongPress, X: x, Y: y, DurationMS: 650})
	case step.Swipe != nil:
		return a.execSwipe(ctx, *step.Swipe)
	case step.Scroll != nil:
		return a.execScroll(ctx, *step.Scroll)
	case step.Type != nil:
		if step.Type.Ref != "" {
			x, y, err := a.resolvePoint(ctx, contract.ActTarget{Ref: step.Type.Ref})
			if err != nil {
				return err
			}
			if err := a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputTap, X: x, Y: y}); err != nil {
				return err
			}
			time.Sleep(150 * time.Millisecond)
		}
		if err := a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputText, Text: step.Type.Text}); err != nil {
			return err
		}
		if step.Type.Submit {
			return a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputKey, Key: "ENTER"})
		}
		return nil
	case step.Key != "":
		return a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputKey, Key: step.Key})
	case step.Wait != nil:
		return a.execWait(ctx, *step.Wait)
	case step.App != "":
		return a.App(ctx, step.App)
	case step.Open != "":
		return a.OpenURL(ctx, step.Open)
	case step.SleepMS > 0:
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(step.SleepMS) * time.Millisecond):
			return nil
		}
	default:
		return fmt.Errorf("%w: empty act step", contract.ErrInvalid)
	}
}

func (a *Agent) resolvePoint(ctx context.Context, target contract.ActTarget) (int, int, error) {
	if target.X != nil && target.Y != nil {
		return *target.X, *target.Y, nil
	}
	if target.ID != "" || target.Desc != "" || target.Text != "" {
		live, err := a.settledUI(ctx, 5*time.Second)
		if err != nil {
			return 0, 0, err
		}
		node, err := contract.ResolveUITarget(live, target)
		if err != nil {
			return 0, 0, err
		}
		x, y := contract.NodeCenter(node.Node)
		return x, y, nil
	}
	if target.Ref == "" {
		return 0, 0, fmt.Errorf("%w: target needs ref, [x,y], or {text|id|desc}", contract.ErrInvalid)
	}
	cached, ok := a.lastUI()
	if ok && (target.Generation == 0 || cached.Generation == target.Generation) {
		if node, found := contract.ResolveUIRef(cached, target.Ref); found {
			x, y := contract.NodeCenter(node.Node)
			return x, y, nil
		}
	}
	live, err := a.settledUI(ctx, 4*time.Second)
	if err != nil {
		return 0, 0, err
	}
	if !ok {
		cached = live
	}
	node, err := contract.FindRefInHierarchy(cached, live, target.Ref, target.Generation)
	if err != nil {
		return 0, 0, err
	}
	x, y := contract.NodeCenter(node.Node)
	return x, y, nil
}

func (a *Agent) screenDims(ctx context.Context) (int, int) {
	st, err := a.Device(ctx)
	if err == nil && st.ScreenWidth > 0 && st.ScreenHeight > 0 {
		return st.ScreenWidth, st.ScreenHeight
	}
	if h, ok := a.lastUI(); ok && len(h.Nodes) > 0 && h.Nodes[0].W > 0 && h.Nodes[0].H > 0 {
		return h.Nodes[0].W, h.Nodes[0].H
	}
	return 1080, 2400
}

func (a *Agent) execSwipe(ctx context.Context, s contract.ActSwipe) error {
	if s.X1 != nil && s.Y1 != nil && s.X2 != nil && s.Y2 != nil {
		return a.DeviceInput(ctx, contract.DeviceInput{
			Kind: contract.InputSwipe, X: *s.X1, Y: *s.Y1, X2: *s.X2, Y2: *s.Y2, DurationMS: s.DurationMS,
		})
	}
	w, h := a.screenDims(ctx)
	x1, y1, x2, y2, err := directionCoords(s.Direction, w/2, h/2, w, h)
	if err != nil {
		return err
	}
	return a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputSwipe, X: x1, Y: y1, X2: x2, Y2: y2, DurationMS: s.DurationMS})
}

func directionCoords(dir string, cx, cy, w, h int) (int, int, int, int, error) {
	switch strings.ToLower(dir) {
	case "up":
		return cx, h * 3 / 4, cx, h / 4, nil
	case "down":
		return cx, h / 4, cx, h * 3 / 4, nil
	case "left":
		return w * 4 / 5, cy, w / 5, cy, nil
	case "right":
		return w / 5, cy, w * 4 / 5, cy, nil
	default:
		return 0, 0, 0, 0, fmt.Errorf("%w: swipe direction must be up, down, left or right", contract.ErrInvalid)
	}
}

func (a *Agent) execScroll(ctx context.Context, s contract.ActScroll) error {
	dir := s.Direction
	if dir == "" {
		dir = "up"
	}
	maxSwipes := s.MaxSwipes
	if maxSwipes <= 0 {
		maxSwipes = 6
	}
	w, h := a.screenDims(ctx)
	cx, cy, bx, by, bw, bh := w/2, h/2, 0, 0, w, h
	if s.In != "" {
		if cached, ok := a.lastUI(); ok {
			if n, found := contract.ResolveUIRef(cached, s.In); found {
				bx, by, bw, bh = n.Node.X, n.Node.Y, n.Node.W, n.Node.H
				cx, cy = bx+bw/2, by+bh/2
			}
		}
	}
	_ = cy
	x1, y1, x2, y2, err := directionCoords(dir, cx, cy, max(bw, 200), max(bh, 200))
	if err != nil {
		return err
	}
	if s.In != "" && (dir == "up" || dir == "down") {
		y1 = by + bh*3/4
		y2 = by + bh/4
		if dir == "down" {
			y1, y2 = y2, y1
		}
	}
	for range maxSwipes {
		if s.Until != "" {
			if ui, err := a.settledUI(ctx, 2*time.Second); err == nil && uiContainsText(ui, s.Until) {
				return nil
			}
		}
		if err := a.DeviceInput(ctx, contract.DeviceInput{Kind: contract.InputSwipe, X: x1, Y: y1, X2: x2, Y2: y2, DurationMS: 350}); err != nil {
			return err
		}
		time.Sleep(350 * time.Millisecond)
	}
	if s.Until != "" {
		ui, err := a.settledUI(ctx, 2*time.Second)
		if err == nil && uiContainsText(ui, s.Until) {
			return nil
		}
		return fmt.Errorf("scroll did not find %q within %d swipes", s.Until, maxSwipes)
	}
	return nil
}

func (a *Agent) execWait(ctx context.Context, w contract.ActWait) error {
	timeout := time.Duration(w.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		ui, err := a.uiHierarchyOnce(ctx)
		if err == nil {
			if waitSatisfied(ui, w) {
				return nil
			}
			lastErr = nil
		} else {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = err
		}
		if time.Now().After(deadline) {
			if lastErr != nil {
				return fmt.Errorf("wait timed out after %s (last ui error: %w)", timeout, lastErr)
			}
			return fmt.Errorf("wait timed out after %s", timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(350 * time.Millisecond):
		}
	}
}

func waitSatisfied(ui contract.UIHierarchy, w contract.ActWait) bool {
	if w.Activity != "" && !strings.Contains(strings.ToLower(ui.Activity), strings.ToLower(w.Activity)) {
		return false
	}
	if w.Text != "" && !uiContainsText(ui, w.Text) {
		return false
	}
	if w.ID != "" && !uiContainsID(ui, w.ID) {
		return false
	}
	if w.Gone != "" && (uiContainsText(ui, w.Gone) || uiContainsID(ui, w.Gone)) {
		return false
	}
	return true
}

func uiContainsText(ui contract.UIHierarchy, needle string) bool {
	q := strings.ToLower(needle)
	for _, n := range ui.Nodes {
		if strings.Contains(strings.ToLower(n.Text), q) || strings.Contains(strings.ToLower(n.Description), q) {
			return true
		}
	}
	return false
}

func uiContainsID(ui contract.UIHierarchy, id string) bool {
	q := strings.ToLower(id)
	for _, n := range ui.Nodes {
		if strings.Contains(strings.ToLower(n.ResourceID), q) {
			return true
		}
	}
	return false
}
