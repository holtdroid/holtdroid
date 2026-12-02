package agent

import (
	"log/slog"
	"net/http"
	"testing"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func TestDevToolsSummaryCDPRequestsAndFilters(t *testing.T) {
	w := newDevToolsWatch(nil, slog.Default())
	tr, err := newTraffic(MITMConfig{Listen: "127.0.0.1:0"}, w, nil, "test", slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	w.proxy = tr.page

	cdp := newCDPPage("target-1", w)
	cdp.emit(contract.DevToolsEntry{
		Type: contract.DevToolsRequestEntry,
		Request: &contract.DevToolsRequest{
			ID: "cdp-1", Method: http.MethodGet, URL: "https://game.example/history/days?n=7",
			Status: 200, MimeType: "application/json", Body: `{"bets":[{"amount":10}]}`,
		},
	})
	cdp.emit(contract.DevToolsEntry{
		Type:    contract.DevToolsConsoleEntry,
		Console: &contract.DevToolsConsole{Source: "console", Level: "warning", Text: "slow frame"},
	})
	cdp.emit(contract.DevToolsEntry{
		Type:    contract.DevToolsConsoleEntry,
		Console: &contract.DevToolsConsole{Source: "exception", Level: "error", Text: "TypeError: x is undefined"},
	})

	a := &Agent{watch: w}

	sum, err := a.DevToolsSummary(t.Context(), contract.DevToolsSummaryQuery{
		Kind: "network", URLPattern: "history/days",
	})
	if err != nil || len(sum.Requests) != 1 || sum.Requests[0].Request.ID != "cdp-1" {
		t.Fatalf("network urlPattern summary = %+v, err=%v", sum, err)
	}
	if sum.Requests[0].Request.Body != "" {
		t.Fatalf("expected body omitted unless IncludeBody/RequestID, got %q", sum.Requests[0].Request.Body)
	}

	one, err := a.DevToolsSummary(t.Context(), contract.DevToolsSummaryQuery{RequestID: "cdp-1"})
	if err != nil || len(one.Requests) != 1 || one.Requests[0].Request.Body != `{"bets":[{"amount":10}]}` {
		t.Fatalf("requestId lookup = %+v, err=%v", one, err)
	}

	errs, err := a.DevToolsSummary(t.Context(), contract.DevToolsSummaryQuery{
		Kind: "console", OnlyErrors: true, Pattern: "typeerror",
	})
	if err != nil || len(errs.Console) != 1 || errs.Console[0].Console.Level != "error" {
		t.Fatalf("console onlyErrors = %+v, err=%v", errs, err)
	}
}
