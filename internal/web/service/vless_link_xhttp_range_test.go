package service

import (
	"testing"

	"github.com/goccy/go-json"
)

// xray-core reads a range written as a bare number, so a link must not lose it.
func TestApplyXhttpExtraParamsKeepsNumericRanges(t *testing.T) {
	cases := []struct {
		name, settings, wantPadding, wantExtra string
	}{
		{
			name:        "numbers become strings",
			settings:    `{"xPaddingBytes":500,"sessionIDLength":8,"scMaxEachPostBytes":500000,"scMinPostsIntervalMs":50}`,
			wantPadding: "500",
			wantExtra:   `{"scMaxEachPostBytes":"500000","scMinPostsIntervalMs":"50","sessionIDLength":"8","xPaddingBytes":"500"}`,
		},
		{
			name:     "numeric core defaults stay off the wire",
			settings: `{"scMaxEachPostBytes":1000000,"scMinPostsIntervalMs":30}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var xhttp map[string]any
			if err := json.Unmarshal([]byte(tc.settings), &xhttp); err != nil {
				t.Fatal(err)
			}
			params := map[string]string{}
			applyXhttpExtraParams(xhttp, params)
			if got := params["x_padding_bytes"]; got != tc.wantPadding {
				t.Errorf("x_padding_bytes = %q, want %q", got, tc.wantPadding)
			}
			if got := params["extra"]; got != tc.wantExtra {
				t.Errorf("extra = %s, want %s", got, tc.wantExtra)
			}
		})
	}
}
