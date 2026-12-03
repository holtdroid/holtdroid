package api

import (
	"context"
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/contract"
)

func TestWaitMITMFlowsKeepsWaitingPastFilteredFlows(t *testing.T) {
	var asked []contract.MITMQuery
	answers := []contract.MITMFlows{
		{Flows: []contract.DevToolsRequest{{Seq: 4, URL: "https://cdn.example.com/a.js"}}, Last: 4},
		{Flows: []contract.DevToolsRequest{{Seq: 5, URL: "https://api.example.com/v1/cart"}}, Last: 5},
	}
	fetch := func(_ context.Context, q contract.MITMQuery) (contract.MITMFlows, error) {
		asked = append(asked, q)
		return answers[len(asked)-1], nil
	}
	keep := func(f contract.DevToolsRequest) bool { return strings.Contains(f.URL, "api.example.com") }
	flows, matched, err := waitMITMFlows(context.Background(), contract.MITMQuery{Since: 3, Wait: 5000}, keep, fetch)
	if err != nil || len(matched) != 1 || matched[0].Seq != 5 || flows.Last != 5 {
		t.Fatalf("flows = %+v, matched = %+v, %v", flows, matched, err)
	}
	if len(asked) != 2 || asked[1].Since != 4 || asked[1].Wait <= 0 || asked[1].Wait > 5000 {
		t.Fatalf("asked %+v", asked)
	}

	asked = nil
	answers = answers[:1]
	_, matched, err = waitMITMFlows(context.Background(), contract.MITMQuery{}, keep, fetch)
	if err != nil || len(matched) != 0 || len(asked) != 1 {
		t.Fatalf("without wait: matched %+v, asked %+v, %v", matched, asked, err)
	}
}
