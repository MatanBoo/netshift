package virtif

import "testing"

func TestIsVirtualContainerOrVMInterface(t *testing.T) {
	virtual := []string{
		"docker0", "docker_gwbridge", "br-abc123", "br-lan",
		"veth0a1b", "veth123", "virbr0", "podman0", "podman1",
		"cni0", "flannel.1", "cilium_host", "cilium_net",
		"lxcbr0", "lxdbr0", "incusbr0", "cali123", "kube-ipvs0", "vxlan.calico",
		"Docker0", "BR-ABC",
	}
	for _, name := range virtual {
		if !IsVirtualContainerOrVMInterface(name) {
			t.Errorf("expected %s to be virtual", name)
		}
	}
	kept := []string{"eth0", "enp1s0", "wlan0", "usb0", "enx001122334455", "ppp0", "wg0", "tailscale0", ""}
	for _, name := range kept {
		if IsVirtualContainerOrVMInterface(name) {
			t.Errorf("did not expect %s to be virtual", name)
		}
	}
}

func TestIsContainerOrVMBridge(t *testing.T) {
	if !IsContainerOrVMBridge("docker0") || !IsContainerOrVMBridge("br-abc") || !IsContainerOrVMBridge("virbr0") {
		t.Fatal("expected docker/libvirt bridges")
	}
	if IsContainerOrVMBridge("veth123") {
		t.Fatal("veth pairs are not bridges")
	}
	if IsContainerOrVMBridge("eth0") {
		t.Fatal("eth0 is not a container bridge")
	}
}

func TestListActiveBridges(t *testing.T) {
	got := ListActiveBridges([]Iface{
		{Name: "eth0", Up: true},
		{Name: "docker0", Up: true},
		{Name: "br-abc", Up: true},
		{Name: "br-down", Up: false},
		{Name: "veth99", Up: true},
		{Name: "virbr0", Up: true},
		{Name: "docker0", Up: true},
	})
	want := []string{"br-abc", "docker0", "virbr0"}
	if len(got) != len(want) {
		t.Fatalf("bridges=%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("bridges=%v want %v", got, want)
		}
	}
}
