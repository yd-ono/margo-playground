package client

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/margo-demo/margo/pkg/margo"
)

func readTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func memGiB() float64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		var kb float64
		if n, _ := fmt.Sscanf(s.Text(), "MemAvailable: %f kB", &kb); n == 1 {
			return float64(int(kb/1024/1024*10)) / 10
		}
	}
	return 0
}

func storageGiB(path string) float64 {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return 0
	}
	return float64(int(float64(st.Bavail)*float64(st.Bsize)/(1<<30)*10)) / 10
}

func arch() string {
	switch runtime.GOARCH {
	case "amd64", "arm64":
		return runtime.GOARCH
	case "arm":
		return "arm"
	}
	return runtime.GOARCH
}

func interfaces(declared []string) []map[string]interface{} {
	seen := map[string]bool{}
	var out []map[string]interface{}
	add := func(t string) {
		if !seen[t] {
			seen[t] = true
			out = append(out, map[string]interface{}{"type": t})
		}
	}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 {
			continue
		}
		dev := "/sys/class/net/" + i.Name
		if _, err := os.Stat(dev + "/device"); err != nil {
			continue // virtual interface (bridge, veth, cni)
		}
		if _, err := os.Stat(dev + "/wireless"); err == nil {
			add("wifi")
		} else {
			add("ethernet")
		}
	}
	for _, d := range declared {
		add(d)
	}
	return out
}

func otelPresent(endpoint string) bool {
	host := strings.TrimPrefix(strings.TrimPrefix(endpoint, "http://"), "https://")
	conn, err := net.DialTimeout("tcp", host, time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func hasHelm() bool {
	kc := os.Getenv("KUBECONFIG")
	if kc == "" {
		return false
	}
	if _, err := os.Stat(kc); err != nil {
		return false
	}
	return exec.Command("kubectl", "get", "--raw", "/readyz", "--request-timeout=3s").Run() == nil
}

// hostCharacteristics builds the profile of this device (what is delegated to Margo).
func (c *Client) hostCharacteristics() []margo.Characteristic {
	vendor := readTrim("/sys/class/dmi/id/sys_vendor")
	if vendor == "" {
		vendor = "Unknown"
	}
	model := readTrim("/sys/class/dmi/id/product_name")
	serial := readTrim("/sys/class/dmi/id/product_serial")
	if serial == "" {
		serial = readTrim("/sys/class/dmi/id/product_uuid")
	}
	if serial == "" {
		serial = c.cfg.ClientID
	}
	chars := []margo.Characteristic{
		{Key: margo.CharNameplate, Properties: map[string]interface{}{"vendor": vendor, "modelNumber": model, "serialNumber": serial}},
		{Key: "margo.org/resource/cpu", Properties: map[string]interface{}{"cpus": []interface{}{map[string]interface{}{"cores": runtime.NumCPU(), "architecture": arch()}}}},
		{Key: "margo.org/resource/memory", Properties: map[string]interface{}{"available": memGiB()}},
		{Key: "margo.org/resource/storage", Properties: map[string]interface{}{"available": storageGiB(c.cfg.StateDir)}},
	}
	// The Compose and Helm deployment technology specifications require CPUs,
	// memory, storage, peripherals and interfaces of every target that supports
	// them: peripherals is reported even when there are none.
	ps := []interface{}{}
	for _, p := range c.cfg.Settings.DeclaredPeripherals {
		ps = append(ps, p)
	}
	ifs := interfaces(c.cfg.Settings.DeclaredInterfaces)
	if ifs == nil {
		ifs = []map[string]interface{}{}
	}
	chars = append(chars,
		margo.Characteristic{Key: "margo.org/peripherals", Properties: map[string]interface{}{"peripherals": ps}},
		margo.Characteristic{Key: "margo.org/interfaces", Properties: map[string]interface{}{"interfaces": ifs}},
		margo.Characteristic{Key: margo.CharServices, Properties: map[string]interface{}{"otelCollector": otelPresent(c.cfg.OTLPEndpoint)}})
	if c.rt.PodmanAvailable() {
		chars = append(chars, margo.Characteristic{Key: margo.DeploymentKeyCompose, Properties: map[string]interface{}{}})
	}
	if hasHelm() {
		chars = append(chars, margo.Characteristic{Key: margo.DeploymentKeyHelm, Properties: map[string]interface{}{}})
	}
	return chars
}

func childCharacteristics(ch ChildTarget) []margo.Characteristic {
	chars := []margo.Characteristic{
		{Key: margo.CharNameplate, Properties: map[string]interface{}{"vendor": ch.Vendor, "modelNumber": ch.Model, "serialNumber": ch.Serial}},
		{Key: "margo.org/resource/cpu", Properties: map[string]interface{}{"cpus": []interface{}{map[string]interface{}{"cores": ch.Cores, "architecture": arch()}}}},
		{Key: "margo.org/resource/memory", Properties: map[string]interface{}{"available": ch.MemoryGiB}},
		{Key: "margo.org/resource/storage", Properties: map[string]interface{}{"available": ch.StorageGiB}},
		{Key: "margo.org/interfaces", Properties: map[string]interface{}{"interfaces": []interface{}{map[string]interface{}{"type": "ethernet"}}}},
		{Key: margo.CharServices, Properties: map[string]interface{}{"otelCollector": true}},
		{Key: margo.DeploymentKeyCompose, Properties: map[string]interface{}{}},
	}
	ps := []interface{}{}
	for _, p := range ch.Peripherals {
		ps = append(ps, p)
	}
	chars = append(chars, margo.Characteristic{Key: "margo.org/peripherals", Properties: map[string]interface{}{"peripherals": ps}})
	return chars
}

// profiles returns the ordered set of profiles this client reports
// (gateway first, then its children).
func (c *Client) profiles() ([]string, map[string][]margo.Characteristic) {
	out := map[string][]margo.Characteristic{}
	order := []string{c.cfg.WorkloadTargetID}
	if c.cfg.Role == "gateway" && !c.cfg.Settings.GatewayHostsWorkloads {
		out[c.cfg.WorkloadTargetID] = []margo.Characteristic{} // see-thru gateway not hosting workloads
	} else {
		out[c.cfg.WorkloadTargetID] = c.hostCharacteristics()
	}
	if c.cfg.Role == "gateway" {
		for _, ch := range c.cfg.Settings.Children {
			id := c.cfg.WorkloadTargetID + "/" + ch.ID
			order = append(order, id)
			out[id] = childCharacteristics(ch)
		}
	}
	return order, out
}

func hashChars(ch []margo.Characteristic) string {
	b, _ := json.Marshal(ch)
	// memory/storage fluctuate: round values in the hash only through the JSON as reported
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func (c *Client) profileChanged() bool {
	order, profs := c.profiles()
	if len(order) != len(c.state.ProfileHash) {
		return true
	}
	for _, id := range order {
		if c.state.ProfileHash[id] != hashChars(profs[id]) {
			// small free-memory/storage drift is reported by the 5 minute refresh
			// only; anything else (collector, technologies, ...) right away
			if strings.Contains(id, "/") || c.state.ProfileSig[id] != sigChars(profs[id]) {
				return true
			}
		}
	}
	return false
}

// reportProfiles sends PUT /api/v1/profile for the device (and children), and
// DELETE for children that disappeared.
func (c *Client) reportProfiles() error {
	order, profs := c.profiles()
	for _, id := range order {
		doc := map[string]interface{}{"characteristics": profs[id]}
		if id == c.cfg.WorkloadTargetID {
			// vendor extension (specification-extensions): host facts for the WFM UI
			doc["x-margo-demo-extensions"] = map[string]interface{}{"host": c.hostExtension()}
		}
		body, _ := json.Marshal(doc)
		resp, _, err := c.call("PUT", "/api/v1/profile/"+margo.TargetRouteParam(id), body, nil)
		if err != nil {
			return err
		}
		c.state.ProfileHash[id] = hashChars(profs[id])
		if c.state.ProfileSig == nil {
			c.state.ProfileSig = map[string]string{}
		}
		c.state.ProfileSig[id] = sigChars(profs[id])
		c.logf("profile reported for %s (%d characteristics) -> %d", id, len(profs[id]), resp.StatusCode)
	}
	for id := range c.state.ProfileHash {
		if _, ok := profs[id]; !ok {
			if _, _, err := c.call("DELETE", "/api/v1/profile/"+margo.TargetRouteParam(id), nil, nil); err == nil {
				c.logf("profile deleted for %s", id)
			}
			delete(c.state.ProfileHash, id)
		}
	}
	c.saveState()
	return nil
}

// sigChars hashes a profile without the fluctuating free memory/storage values.
func sigChars(ch []margo.Characteristic) string {
	var keep []margo.Characteristic
	for _, c := range ch {
		if c.Key == "margo.org/resource/memory" || c.Key == "margo.org/resource/storage" {
			continue
		}
		keep = append(keep, c)
	}
	return hashChars(keep)
}
