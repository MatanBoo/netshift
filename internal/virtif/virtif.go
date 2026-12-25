package virtif

import (
	"net"
	"sort"
	"strings"
)

// virtualPrefixes are Linux netdev names used by Docker, Podman, LXC/Incus,
// libvirt/KVM, CNI, and overlay networks. These must never be treated as WAN
// links or have their routes rewritten by netshift.
var virtualPrefixes = []string{
	"docker",
	"br-",
	"veth",
	"virbr",
	"podman",
	"cni",
	"flannel",
	"cilium",
	"lxc",
	"lxdbr",
	"incusbr",
	"cali",
	"kube-ipvs",
	"vxlan",
}

// IsVirtualContainerOrVMInterface reports whether name is a container, VM, or
// overlay virtual interface that netshift must leave alone.
func IsVirtualContainerOrVMInterface(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return false
	}
	if n == "docker0" {
		return true
	}
	for _, p := range virtualPrefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

// IsContainerOrVMBridge reports whether name is a container or VM bridge
// (not a veth pair) suitable for status visibility.
func IsContainerOrVMBridge(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" || strings.HasPrefix(n, "veth") {
		return false
	}
	return IsVirtualContainerOrVMInterface(n)
}

// ListBridges returns sorted unique container/VM bridge names from names.
func ListBridges(names []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0)
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] || !IsContainerOrVMBridge(name) {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Iface is a live host interface used when listing active bridges.
type Iface struct {
	Name string
	Up   bool
}

// ListActiveBridges returns up container/VM bridges from ifaces.
func ListActiveBridges(ifaces []Iface) []string {
	names := make([]string, 0, len(ifaces))
	for _, iface := range ifaces {
		if !iface.Up {
			continue
		}
		names = append(names, iface.Name)
	}
	return ListBridges(names)
}

// HostIfaces lists live interfaces. Tests can replace this.
func HostIfaces() ([]Iface, error) {
	list, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]Iface, 0, len(list))
	for _, iface := range list {
		out = append(out, Iface{
			Name: iface.Name,
			Up:   iface.Flags&net.FlagUp != 0,
		})
	}
	return out, nil
}

// DetectActiveBridges lists currently up container/VM bridges on the host.
func DetectActiveBridges() []string {
	ifaces, err := HostIfaces()
	if err != nil {
		return []string{}
	}
	return ListActiveBridges(ifaces)
}
