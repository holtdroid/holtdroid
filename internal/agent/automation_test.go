package agent

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func TestPreprocessAutomationJS(t *testing.T) {
	src := `
export const watchers = [{ name: "perm", match: { text: "Allow" }, run() {} }]
export default async function onStart({ ui }) {
  ui.tap({ text: "Sign in" })
}
`
	got := preprocessAutomationJS(src)
	if strings.Contains(got, "export ") {
		t.Fatalf("export keyword remained:\n%s", got)
	}
	if !strings.Contains(got, "const watchers =") || !strings.Contains(got, "async function onStart(") {
		t.Fatalf("unexpected preprocessed JS:\n%s", got)
	}
}

func TestAutomationOnStartAndWatcher(t *testing.T) {
	dev := &nativeTestDevice{
		shellOut: func(cmd string) string {
			if strings.Contains(cmd, "uiautomator dump") {
				return `<hierarchy rotation="0">
  <node index="0" text="Sign in" resource-id="com.example:id/login_btn" class="android.widget.Button" package="com.example" content-desc="" checkable="false" checked="false" clickable="true" enabled="true" focusable="true" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[100,200][300,280]" />
  <node index="1" text="Email" resource-id="com.example:id/email_input" class="android.widget.EditText" package="com.example" content-desc="" checkable="false" checked="false" clickable="true" enabled="true" focusable="true" focused="false" scrollable="false" long-clickable="true" password="false" selected="false" bounds="[100,320][500,400]" />
  <node index="2" text="While using the app" resource-id="com.android.permissioncontroller:id/permission_allow_foreground_only_button" class="android.widget.Button" package="com.android.permissioncontroller" content-desc="" checkable="false" checked="false" clickable="true" enabled="true" focusable="true" focused="false" scrollable="false" long-clickable="false" password="false" selected="false" bounds="[120,900][480,980]" />
</hierarchy>`
			}
			return ""
		},
	}
	a := &Agent{
		cfg: Config{Package: "com.example"},
		dev: dev,
		log: slog.New(slog.DiscardHandler),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Run an onStart hook using both global helpers and destructured context.
	run, err := a.RunAutomation(ctx, contract.RunAutomation{
		Name: "auto-login",
		Source: `
export function onStart({ ui, params, log, sleep }) {
  log("logging in as " + params.user);
  ui.type({ id: "com.example:id/email_input" }, params.user);
  ui.tap({ text: "Sign in" });
  sleep(5);
}
`,
		Params: map[string]any{"user": "qa@example.com"},
		Keep:   true,
	})
	if err != nil {
		t.Fatalf("RunAutomation: %v", err)
	}
	if !run.OK {
		t.Fatalf("RunAutomation failed: %s", run.Error)
	}

	dev.mu.Lock()
	joined := strings.Join(dev.shells, "\n")
	dev.mu.Unlock()
	if !strings.Contains(joined, "input text") || !strings.Contains(joined, "input tap 200 240") {
		t.Fatalf("expected type and tap on Sign in center (200,240), got:\n%s", joined)
	}

	// 2. Register both declarative and imperative watchers via SetAutomation and trigger a watcher tick.
	dev.mu.Lock()
	dev.shells = nil
	dev.mu.Unlock()

	st, err := a.SetAutomation(ctx, []contract.AutomationScript{
		{
			Name: "perm-dismiss",
			Source: `
watch("allow-location", { scope: "system", textAny: ["While using the app", "Allow"], cooldownMs: 100 }, ({ ui, log }) => {
  ui.tap({ text: "While using the app" });
  log("dismissed permission");
});
`,
		},
	}, nil)
	if err != nil {
		t.Fatalf("SetAutomation: %v", err)
	}
	if len(st.ActiveWatchers) != 1 || st.ActiveWatchers[0] != "allow-location" {
		t.Fatalf("ActiveWatchers = %v, want [allow-location]", st.ActiveWatchers)
	}

	a.auto.tickWatchers(ctx, a)

	dev.mu.Lock()
	joined = strings.Join(dev.shells, "\n")
	dev.mu.Unlock()
	if !strings.Contains(joined, "input tap 300 940") {
		t.Fatalf("watcher did not tap permission button center (300,940), got:\n%s", joined)
	}

	logs, err := a.ScriptLogs(ctx, 20)
	if err != nil {
		t.Fatalf("ScriptLogs: %v", err)
	}
	if len(logs) == 0 {
		t.Fatalf("expected script logs")
	}
	foundWatcherLog := false
	for _, e := range logs {
		if strings.Contains(e.Message, "dismissed permission") {
			foundWatcherLog = true
		}
	}
	if !foundWatcherLog {
		t.Fatalf("expected watcher log entry, got %+v", logs)
	}

	// 3. Pausing watchers prevents firing even when matching node is present.
	paused := true
	if _, err := a.SetAutomation(ctx, st.Scripts, &paused); err != nil {
		t.Fatalf("pause: %v", err)
	}
	dev.mu.Lock()
	dev.shells = nil
	dev.mu.Unlock()
	time.Sleep(120 * time.Millisecond)
	a.auto.tickWatchers(ctx, a)
	dev.mu.Lock()
	count := len(dev.shells)
	dev.mu.Unlock()
	if count != 0 {
		t.Fatalf("expected no adb shells while paused, got %d", count)
	}
}
