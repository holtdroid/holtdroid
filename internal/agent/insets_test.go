package agent

import (
	"reflect"
	"testing"

	"github.com/holtdroid/holtdroid/internal/contract"
)

func TestParseSystemBars(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []contract.DisplayBars
	}{
		{
			name: "android 15 with a second display",
			in: `  Display: mDisplayId=14
      mDisplayFrame=Rect(0, 0 - 720, 1280)
  Display: mDisplayId=0 (organized)
      mDisplayFrame=Rect(0, 0 - 1080, 1920)
        InsetsSource id=a5d80000 type=statusBars frame=[0,0][1080,72] visible=true flags= sideHint=TOP boundingRects=null
        InsetsSource id=a5d80005 type=mandatorySystemGestures frame=[0,0][1080,96] visible=true flags= sideHint=TOP
        InsetsSource id=3 type=ime frame=[0,0][0,0] visible=false flags= sideHint=NONE boundingRects=null
        InsetsSource id=41310001 type=navigationBars frame=[0,1848][1080,1920] visible=true flags=SUPPRESS_SCRIM sideHint=BOTTOM
        InsetsSource id=41310004 type=systemGestures frame=[0,0][90,1920] visible=true flags= sideHint=LEFT boundingRects=null
      mDisplayFrame=Rect(0, 0 - 1080, 1920)
        mSource=InsetsSource id=41310001 type=navigationBars frame=[0,1848][1080,1920] visible=true flags= sideHint=BOTTOM
`,
			want: []contract.DisplayBars{{ID: 0, Width: 1080, Height: 1920, Top: 72, Bottom: 72}},
		},
		{
			name: "android 12, landscape navigation bar on the right",
			in: `  Display: mDisplayId=0
      mDisplayFrame=Rect(0, 0 - 2400, 1080)
      InsetsSource type=ITYPE_STATUS_BAR frame=[0,0][2400,63] visible=true
      InsetsSource type=ITYPE_NAVIGATION_BAR frame=[2274,0][2400,1080] visible=true
`,
			want: []contract.DisplayBars{{ID: 0, Width: 2400, Height: 1080, Top: 63, Right: 126}},
		},
		{
			name: "hidden bars",
			in: `  Display: mDisplayId=0
      mDisplayFrame=Rect(0, 0 - 1080, 2400)
        InsetsSource id=1 type=statusBars frame=[0,0][1080,136] visible=false
`,
			want: []contract.DisplayBars{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseSystemBars(tt.in).Displays; !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
