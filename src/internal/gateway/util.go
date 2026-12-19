package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Event is one record of interface traffic shown in the UI "Interface monitor".
type Event struct {
	Seq      uint64    `json:"seq"`
	Time     time.Time `json:"time"`
	Channel  string    `json:"channel"` // margo-wm | mis | flightctl | registry | north | gateway
	Client   string    `json:"client,omitempty"`
	Method   string    `json:"method,omitempty"`
	Path     string    `json:"path,omitempty"`
	Status   int       `json:"status,omitempty"`
	Summary  string    `json:"summary,omitempty"`
	Request  string    `json:"request,omitempty"`
	Response string    `json:"response,omitempty"`
	Headers  string    `json:"headers,omitempty"`
}

type EventLog struct {
	mu   sync.Mutex
	seq  uint64
	buf  []Event
	size int
}

func NewEventLog(n int) *EventLog { return &EventLog{size: n} }

func (l *EventLog) Add(e Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	e.Seq = l.seq
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	l.buf = append(l.buf, e)
	if len(l.buf) > l.size {
		l.buf = l.buf[len(l.buf)-l.size:]
	}
}

// Clear drops buffered events (sequence numbers keep increasing).
func (l *EventLog) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = nil
}

func (l *EventLog) Since(seq uint64, channel string, limit int) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []Event{}
	for _, e := range l.buf {
		if e.Seq > seq && (channel == "" || strings.Contains(channel, e.Channel)) {
			out = append(out, e)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// blobCache stores content-addressed blobs (bundles, resources) on disk.
type blobCache struct {
	dir string
	mu  sync.Mutex
}

func newBlobCache(dir string) *blobCache {
	_ = os.MkdirAll(dir, 0o700)
	return &blobCache{dir: dir}
}

func (b *blobCache) path(d string) string {
	return filepath.Join(b.dir, strings.ReplaceAll(d, ":", "_"))
}

func (b *blobCache) Put(d string, data []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.path(d)
	if _, err := os.Stat(p); err == nil {
		return
	}
	_ = os.WriteFile(p, data, 0o600)
}

func (b *blobCache) Get(d string) ([]byte, bool) {
	data, err := os.ReadFile(b.path(d))
	return data, err == nil
}

// rateLimiter is a per-client fixed-window limiter used to demonstrate the
// 429 Too Many Requests retry semantics.
type rateLimiter struct {
	mu     sync.Mutex
	window time.Time
	counts map[string]int
}

func newRateLimiter() *rateLimiter { return &rateLimiter{counts: map[string]int{}} }

// Allow returns (allowed, secondsUntilReset).
func (r *rateLimiter) Allow(client string, perMinute int) (bool, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if now.Sub(r.window) >= time.Minute {
		r.window = now.Truncate(time.Minute)
		r.counts = map[string]int{}
	}
	r.counts[client]++
	if perMinute > 0 && r.counts[client] > perMinute {
		return false, int(time.Minute-now.Sub(r.window))/int(time.Second) + 1
	}
	return true, 0
}

// keepOperatorLabels returns the labels of a device that is registered or
// approved again under its client id: the new margo.org/ labels describe the
// new registration, and the labels the operator gave the device (site, line,
// ...) are carried over unless the new registration sets them itself.
func keepOperatorLabels(old, labels map[string]string) map[string]string {
	if labels == nil {
		labels = map[string]string{}
	}
	for k, v := range old {
		if _, set := labels[k]; !set && !strings.HasPrefix(k, "margo.org/") {
			labels[k] = v
		}
	}
	return labels
}

// registrationLabels returns the labels of a device registered or approved
// (again): fixed (the margo.org/ labels of this registration) always apply; the
// labels the operator gave the device before are carried over; initial (the
// labels written in a zero-touch claim or in the enrollment request) are only
// the starting point of a device seen for the first time, so they are applied
// only while the device has no labels of the operator yet. margo.org/ labels
// in initial (such as margo.org/simulated of a claim) describe the device and
// always apply, unless fixed sets them.
func registrationLabels(old, fixed, initial map[string]string) map[string]string {
	labels := keepOperatorLabels(old, fixed)
	firstTime := true
	for k := range old {
		if !strings.HasPrefix(k, "margo.org/") {
			firstTime = false
			break
		}
	}
	for k, v := range initial {
		if _, set := labels[k]; set {
			continue
		}
		if firstTime || strings.HasPrefix(k, "margo.org/") {
			labels[k] = v
		}
	}
	return labels
}

// enrollmentRequestLabels splits the labels of a flightctl enrollment request:
// fixed are the margo.org/ labels that describe this enrollment (margo.org/k8s,
// margo.org/serial); initial are the site and line written at provisioning,
// which are only the starting point of a device approved for the first time
// (see registrationLabels). Automatic and manual approvals use the same split.
func enrollmentRequestLabels(labels map[string]interface{}) (fixed, initial map[string]string) {
	fixed, initial = map[string]string{}, map[string]string{}
	if k, ok := labels["margo.org/k8s"].(string); ok {
		fixed["margo.org/k8s"] = k
	}
	if v, ok := labels["margo.org/serial"].(string); ok && v != "" {
		fixed["margo.org/serial"] = v
	}
	for _, k := range []string{"site", "line"} {
		if v, ok := labels[k].(string); ok && v != "" {
			initial[k] = v
		}
	}
	return fixed, initial
}
