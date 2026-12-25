//go:build linux

package detect

import "testing"

func TestSkipVirtualInterfaces(t *testing.T) {
	skipped := []string{"docker0", "veth123", "br-abc", "virbr0", "podman0", "cni0", "flannel.1", "cilium_host", "lxcbr0", "lxdbr0", "incusbr0", "cali123", "kube-ipvs0", "vxlan.calico", "tun0", "wg0", "tailscale0", "nordlynx", "proton0", "mullvad-wg", "zt0", "ppp0"}
	for _, name := range skipped {
		if !skipInterface(name) {
			t.Errorf("expected to skip %s", name)
		}
	}
	kept := []string{"eth0", "enp1s0", "wlan0", "usb0", "enx001122334455"}
	for _, name := range kept {
		if skipInterface(name) {
			t.Errorf("did not expect to skip %s", name)
		}
	}
}

func TestBackupNameAndScore(t *testing.T) {
	if !isBackupName("usb0") || !isBackupName("enxdeadbeef") {
		t.Fatal("usb/enx should be treated as backup candidates")
	}
	if roleScore("eth0") <= roleScore("usb0") {
		t.Fatal("ethernet should outrank usb tethering for primary selection")
	}
	if roleScore("wlan0") <= roleScore("enx0") {
		t.Fatal("wifi should outrank usb tethering for primary selection")
	}
}
