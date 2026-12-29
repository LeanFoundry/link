package service

import (
	"os"
	"path/filepath"
	"testing"
)

// The core reads XRAY_LOCATION_ASSET when it is set, so an update must land there.
func TestUpdateGeofileInstallsIntoXrayAssetFolder(t *testing.T) {
	srv, _ := geofileServer(t, []fakeUpstream{{repo: "a", assets: map[string]string{"geoip.dat": "new geoip payload"}}})
	binFolder := geofileTestEnv(t, map[string]geofileEntry{
		"geoip.dat": {srv.URL + "/a", "geoip.dat", "geoip.dat"},
	})
	shared := t.TempDir()
	t.Setenv("XRAY_LOCATION_ASSET", shared)

	var restarted bool
	restartStub(t, &restarted)

	if err := (&ServerService{}).UpdateGeofile(""); err != nil {
		t.Fatalf("UpdateGeofile: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(shared, "geoip.dat"))
	if err != nil || string(got) != "new geoip payload" {
		t.Fatalf("asset folder geoip.dat = %q, %v; want the downloaded file", got, err)
	}
	if _, err := os.Stat(filepath.Join(binFolder, "geoip.dat")); !os.IsNotExist(err) {
		t.Fatalf("bin folder geoip.dat: %v, want nothing written there", err)
	}
}
