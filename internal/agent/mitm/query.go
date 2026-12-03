package mitm

import (
	"slices"

	"github.com/holtdroid/holtdroid/contract"
)

// Select answers q from a ring of flows, oldest first, whose newest seq is
// last. The flows it returns have no bodies.
func Select(flows []contract.DevToolsRequest, last int64, q contract.MITMQuery) (contract.MITMFlows, error) {
	match, err := q.Matcher()
	if err != nil {
		return contract.MITMFlows{}, err
	}
	out := contract.MITMFlows{Flows: []contract.DevToolsRequest{}, Last: last}
	if q.Windowed() {
		for _, f := range flows {
			if !match(f) {
				continue
			}
			if q.Limit > 0 && len(out.Flows) == q.Limit {
				out.More, out.Last = true, out.Flows[len(out.Flows)-1].Seq
				break
			}
			out.Flows = append(out.Flows, f)
		}
	} else {
		for _, f := range slices.Backward(flows) {
			if q.Limit > 0 && len(out.Flows) == q.Limit {
				break
			}
			if match(f) {
				out.Flows = append(out.Flows, f)
			}
		}
		slices.Reverse(out.Flows)
	}
	for i := range out.Flows {
		out.Flows[i].Body, out.Flows[i].PostData = "", ""
	}
	return out, nil
}
