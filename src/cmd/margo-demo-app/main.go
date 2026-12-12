// margo-demo-app is the sample workload used by the demo application packages.
// It renders its configuration (Margo parameters arrive as environment
// variables / Helm values), optionally counts visits in Redis, and publishes
// OpenTelemetry metrics over OTLP/HTTP to the collector injected by the device.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

var (
	requests atomic.Int64
	started  = time.Now()
)

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func redisIncr(addr, key string) (string, error) {
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return "", err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	fmt.Fprintf(c, "*2\r\n$4\r\nINCR\r\n$%d\r\n%s\r\n", len(key), key)
	line, err := bufio.NewReader(c).ReadString('\n')
	return strings.TrimSpace(strings.TrimPrefix(line, ":")), err
}

var page = template.Must(template.New("p").Parse(`<!doctype html><html><head><meta charset="utf-8"><title>{{.Title}}</title>
<style>body{font-family:"Red Hat Text",system-ui,sans-serif;margin:0;background:#f2f2f2;color:#151515}
header{background:{{.Color}};color:#fff;padding:24px 32px}h1{margin:0;font-family:"Red Hat Display",sans-serif}
main{padding:24px 32px}table{border-collapse:collapse;background:#fff}td,th{padding:6px 12px;border:1px solid #d2d2d2;text-align:left;font-family:monospace}
.big{font-size:2rem;margin:16px 0}</style></head><body><header><h1>{{.Title}}</h1><div>{{.Subtitle}}</div></header><main>
<p class="big">{{.Greeting}}</p>{{if .Visits}}<p>Visits stored in Redis: <b>{{.Visits}}</b></p>{{end}}
<h3>Configuration received (Margo parameters)</h3><table>{{range .Env}}<tr><th>{{.K}}</th><td>{{.V}}</td></tr>{{end}}</table>
<p>Host: {{.Host}} · uptime {{.Uptime}}</p></main></body></html>`))

type kv struct{ K, V string }

func handler(w http.ResponseWriter, r *http.Request) {
	requests.Add(1)
	if r.URL.Path == "/healthz" {
		w.Write([]byte("ok"))
		return
	}
	var vars []kv
	for _, e := range os.Environ() {
		k, v, _ := strings.Cut(e, "=")
		if strings.HasPrefix(k, "APP_") || strings.HasPrefix(k, "MARGO_") || strings.Contains(k, "OTEL_") || k == "SITE_ID" || k == "POLL_FREQUENCY" {
			vars = append(vars, kv{k, v})
		}
	}
	sort.Slice(vars, func(i, j int) bool { return vars[i].K < vars[j].K })
	visits := ""
	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		if v, err := redisIncr(addr, "visits"); err == nil {
			visits = v
		} else {
			visits = "redis unavailable: " + err.Error()
		}
	}
	h, _ := os.Hostname()
	_ = page.Execute(w, map[string]interface{}{
		"Title": env("APP_TITLE", "Margo demo workload"), "Subtitle": env("APP_SUBTITLE", ""),
		"Greeting": strings.TrimSpace(env("APP_GREETING", "Hello") + ", " + env("APP_ADDRESSEE", "World") + "!"),
		"Color":    env("APP_COLOR", "#ee0000"), "Env": vars, "Visits": visits, "Host": h, "Uptime": time.Since(started).Round(time.Second),
	})
}

func otlpLoop() {
	ep := os.Getenv("HTTP_OTEL_EXPORTER_OTLP_ENDPOINT")
	if ep == "" {
		ep = os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	}
	if ep == "" {
		log.Print("no OTLP endpoint injected; metrics publishing disabled")
		return
	}
	log.Printf("publishing OTLP metrics to %s", ep)
	svc := env("OTEL_SERVICE_NAME", env("MARGO_APPLICATION_ID", "margo-demo-app"))
	for range time.Tick(15 * time.Second) {
		now := fmt.Sprint(time.Now().UnixNano())
		attr := func(k, v string) map[string]interface{} {
			return map[string]interface{}{"key": k, "value": map[string]string{"stringValue": v}}
		}
		body, _ := json.Marshal(map[string]interface{}{"resourceMetrics": []interface{}{map[string]interface{}{
			"resource": map[string]interface{}{"attributes": []interface{}{attr("service.name", svc),
				attr("margo.deployment.id", os.Getenv("MARGO_DEPLOYMENT_ID")), attr("margo.component", os.Getenv("MARGO_COMPONENT"))}},
			"scopeMetrics": []interface{}{map[string]interface{}{"scope": map[string]string{"name": "margo-demo-app"}, "metrics": []interface{}{
				map[string]interface{}{"name": "demo_app_http_requests", "sum": map[string]interface{}{"aggregationTemporality": 2, "isMonotonic": true,
					"dataPoints": []interface{}{map[string]interface{}{"timeUnixNano": now, "asInt": fmt.Sprint(requests.Load())}}}},
				map[string]interface{}{"name": "demo_app_uptime_seconds", "gauge": map[string]interface{}{
					"dataPoints": []interface{}{map[string]interface{}{"timeUnixNano": now, "asDouble": time.Since(started).Seconds()}}}},
			}}},
		}}})
		resp, err := http.Post(strings.TrimSuffix(ep, "/")+"/v1/metrics", "application/json", bytes.NewReader(body))
		if err == nil {
			resp.Body.Close()
		}
	}
}

func main() {
	go otlpLoop()
	addr := ":" + env("PORT", "8080")
	log.Printf("margo-demo-app listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, http.HandlerFunc(handler)))
}
