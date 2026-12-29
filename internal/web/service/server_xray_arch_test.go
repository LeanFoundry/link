package service

import "testing"

// Release asset names upstream publishes; every 32-bit ARM build has GOARCH "arm".
func TestXrayReleaseArch(t *testing.T) {
	cases := []struct{ goarch, goarm, want string }{
		{"arm", "7", "arm32-v7a"},
		{"arm", "7,hardfloat", "arm32-v7a"},
		{"arm", "6", "arm32-v6"},
		{"arm", "5", "arm32-v5"},
		{"amd64", "", "64"},
		{"arm64", "", "arm64-v8a"},
	}
	for _, tc := range cases {
		t.Run(tc.goarch+"/"+tc.goarm, func(t *testing.T) {
			if got := xrayReleaseArch(tc.goarch, tc.goarm); got != tc.want {
				t.Errorf("xrayReleaseArch(%q, %q) = %q, want %q", tc.goarch, tc.goarm, got, tc.want)
			}
		})
	}
}
