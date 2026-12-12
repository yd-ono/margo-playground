package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// metricsLoop publishes the WFM client's own workload observability data to
// the device's OpenTelemetry collector using OTLP (HTTP/JSON encoding).
func (c *Client) metricsLoop() {
	hc := &http.Client{Timeout: 5 * time.Second}
	for range time.Tick(30 * time.Second) {
		if c.cfg.OTLPEndpoint == "" {
			continue
		}
		now := fmt.Sprint(time.Now().UnixNano())
		keys := make([]string, 0, len(c.metrics))
		for k := range c.metrics {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var ms []map[string]interface{}
		for _, k := range keys {
			v := c.metrics[k]
			name := "margo.wfm_client." + k
			pt := map[string]interface{}{"timeUnixNano": now, "asDouble": v}
			if strings.HasSuffix(k, "_total") {
				ms = append(ms, map[string]interface{}{"name": name, "sum": map[string]interface{}{"aggregationTemporality": 2, "isMonotonic": true, "dataPoints": []interface{}{pt}}})
			} else {
				ms = append(ms, map[string]interface{}{"name": name, "gauge": map[string]interface{}{"dataPoints": []interface{}{pt}}})
			}
		}
		attr := func(k, v string) map[string]interface{} {
			return map[string]interface{}{"key": k, "value": map[string]string{"stringValue": v}}
		}
		body, _ := json.Marshal(map[string]interface{}{"resourceMetrics": []interface{}{map[string]interface{}{
			"resource":     map[string]interface{}{"attributes": []interface{}{attr("service.name", "margo-wfm-client"), attr("margo.client.id", c.cfg.ClientID)}},
			"scopeMetrics": []interface{}{map[string]interface{}{"scope": map[string]string{"name": "margo-wfm-client"}, "metrics": ms}},
		}}})
		resp, err := hc.Post(strings.TrimSuffix(c.cfg.OTLPEndpoint, "/")+"/v1/metrics", "application/json", bytes.NewReader(body))
		if err == nil {
			resp.Body.Close()
		}
	}
}
