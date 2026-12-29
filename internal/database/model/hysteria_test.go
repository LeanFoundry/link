package model

import "testing"

// Xray's hysteria inbound authenticates on "auth": VLESS-shaped clients would leave nobody able to connect.
func TestGenXrayInboundConfigHysteria(t *testing.T) {
	ib := &Inbound{
		Protocol: "hysteria",
		Port:     8443,
		Settings: `{"clients":[{"id":"b831381d-6324-4d53-ad4f-8cda48b30812","email":"a@x","flow":"xtls-rprx-vision"}]}`,
	}
	const want = `{"clients":[{"auth":"b831381d-6324-4d53-ad4f-8cda48b30812","email":"a@x","level":0}],"version":2}`
	if got := string(ib.GenXrayInboundConfig().Settings); got != want {
		t.Fatalf("settings = %s, want %s", got, want)
	}
}
