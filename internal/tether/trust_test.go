package tether

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsUSBTetherIface(t *testing.T) {
	cases := []struct {
		name, driver string
		want         bool
	}{
		{"usb0", "", true},
		{"rndis0", "", true},
		{"ncm0", "", true},
		{"enxda0c7573d807", "rndis_host", true},
		{"enxda0c7573d807", "cdc_ncm", true},
		{"enx00e04c680001", "r8152", false},
		{"eth0", "e1000e", false},
		{"wlan0", "iwlwifi", false},
		{"tailscale0", "", false},
		{"lo", "", false},
	}
	for _, tc := range cases {
		if got := IsUSBTetherIface(tc.name, tc.driver); got != tc.want {
			t.Errorf("%s driver=%s got %v want %v", tc.name, tc.driver, got, tc.want)
		}
	}
}

func TestRequestFromUSBAllowsPeerAndRejectsLANAndProxy(t *testing.T) {
	nets := []USBNet{MustParseUSBNet("usb0", "192.168.42.173/24")}

	usbReq := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	usbReq.RemoteAddr = "192.168.42.129:54321"
	if !RequestFromUSB(usbReq, nets) {
		t.Fatal("USB peer should be trusted")
	}

	lanReq := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	lanReq.RemoteAddr = "192.168.1.50:54321"
	if RequestFromUSB(lanReq, nets) {
		t.Fatal("LAN peer must not be trusted")
	}

	spoof := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	spoof.RemoteAddr = "192.168.1.50:54321"
	spoof.Header.Set("X-Forwarded-For", "192.168.42.129")
	if RequestFromUSB(spoof, nets) {
		t.Fatal("X-Forwarded-For must not grant USB trust")
	}

	usbWithProxy := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	usbWithProxy.RemoteAddr = "192.168.42.129:54321"
	usbWithProxy.Header.Set("X-Forwarded-For", "192.168.42.129")
	if RequestFromUSB(usbWithProxy, nets) {
		t.Fatal("proxy headers must deny USB trust even on a USB peer")
	}

	loop := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	loop.RemoteAddr = "127.0.0.1:9"
	if RequestFromUSB(loop, nets) {
		t.Fatal("loopback must not be USB trusted")
	}
}
