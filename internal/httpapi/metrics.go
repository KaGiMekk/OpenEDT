package httpapi

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type metricsRegistry struct {
	mu                      sync.RWMutex
	httpRequests            map[httpMetricKey]int64
	httpDurationSeconds     map[httpMetricKey]float64
	artifactUploadBytes     int64
	impactDurationSeconds   operationDuration
	baselineDurationSeconds operationDuration
}

type httpMetricKey struct {
	Method string
	Route  string
	Status int
}

type operationDuration struct {
	Count int64
	Sum   float64
}

func newMetricsRegistry() *metricsRegistry {
	return &metricsRegistry{
		httpRequests:        map[httpMetricKey]int64{},
		httpDurationSeconds: map[httpMetricKey]float64{},
	}
}

func (m *metricsRegistry) recordHTTP(method string, route string, status int, duration time.Duration) {
	if m == nil {
		return
	}
	if status == 0 {
		status = http.StatusOK
	}
	route = strings.TrimSpace(route)
	if route == "" {
		route = "unmatched"
	}
	key := httpMetricKey{Method: method, Route: route, Status: status}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.httpRequests[key]++
	m.httpDurationSeconds[key] += duration.Seconds()
}

func (m *metricsRegistry) recordArtifactUploadBytes(bytes int64) {
	if m == nil || bytes <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.artifactUploadBytes += bytes
}

func (m *metricsRegistry) recordImpactDuration(duration time.Duration) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.impactDurationSeconds.Count++
	m.impactDurationSeconds.Sum += duration.Seconds()
}

func (m *metricsRegistry) recordBaselineDuration(duration time.Duration) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.baselineDurationSeconds.Count++
	m.baselineDurationSeconds.Sum += duration.Seconds()
}

func (m *metricsRegistry) render() string {
	if m == nil {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	var out strings.Builder
	out.WriteString("# HELP openedt_build_info OpenEDT build information.\n")
	out.WriteString("# TYPE openedt_build_info gauge\n")
	out.WriteString("openedt_build_info{version=\"0.1.0\"} 1\n")

	out.WriteString("# HELP openedt_http_requests_total Total HTTP requests by method, route, and status.\n")
	out.WriteString("# TYPE openedt_http_requests_total counter\n")
	for _, key := range sortedHTTPMetricKeys(m.httpRequests) {
		out.WriteString(fmt.Sprintf("openedt_http_requests_total{method=%q,route=%q,status=%q} %d\n", key.Method, key.Route, fmt.Sprint(key.Status), m.httpRequests[key]))
	}

	out.WriteString("# HELP openedt_http_request_duration_seconds_sum Total HTTP request duration seconds by method, route, and status.\n")
	out.WriteString("# TYPE openedt_http_request_duration_seconds_sum counter\n")
	for _, key := range sortedHTTPMetricKeys(m.httpDurationSeconds) {
		out.WriteString(fmt.Sprintf("openedt_http_request_duration_seconds_sum{method=%q,route=%q,status=%q} %.6f\n", key.Method, key.Route, fmt.Sprint(key.Status), m.httpDurationSeconds[key]))
	}
	out.WriteString("# HELP openedt_http_request_duration_seconds_count Total HTTP request duration observations by method, route, and status.\n")
	out.WriteString("# TYPE openedt_http_request_duration_seconds_count counter\n")
	for _, key := range sortedHTTPMetricKeys(m.httpRequests) {
		out.WriteString(fmt.Sprintf("openedt_http_request_duration_seconds_count{method=%q,route=%q,status=%q} %d\n", key.Method, key.Route, fmt.Sprint(key.Status), m.httpRequests[key]))
	}

	out.WriteString("# HELP openedt_http_errors_total Total HTTP error responses by method, route, and status.\n")
	out.WriteString("# TYPE openedt_http_errors_total counter\n")
	for _, key := range sortedHTTPMetricKeys(m.httpRequests) {
		if key.Status >= 400 {
			out.WriteString(fmt.Sprintf("openedt_http_errors_total{method=%q,route=%q,status=%q} %d\n", key.Method, key.Route, fmt.Sprint(key.Status), m.httpRequests[key]))
		}
	}

	out.WriteString("# HELP openedt_artifact_upload_bytes_total Total artifact upload bytes accepted by the API.\n")
	out.WriteString("# TYPE openedt_artifact_upload_bytes_total counter\n")
	out.WriteString(fmt.Sprintf("openedt_artifact_upload_bytes_total %d\n", m.artifactUploadBytes))

	writeOperationDuration(&out, "openedt_impact_analysis_duration_seconds", "Impact analysis duration seconds.", m.impactDurationSeconds)
	writeOperationDuration(&out, "openedt_baseline_creation_duration_seconds", "Baseline creation duration seconds.", m.baselineDurationSeconds)
	return out.String()
}

func sortedHTTPMetricKeys[T any](values map[httpMetricKey]T) []httpMetricKey {
	keys := make([]httpMetricKey, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		if keys[i].Route != keys[j].Route {
			return keys[i].Route < keys[j].Route
		}
		if keys[i].Method != keys[j].Method {
			return keys[i].Method < keys[j].Method
		}
		return keys[i].Status < keys[j].Status
	})
	return keys
}

func writeOperationDuration(out *strings.Builder, name string, help string, value operationDuration) {
	out.WriteString("# HELP " + name + "_sum " + help + "\n")
	out.WriteString("# TYPE " + name + "_sum counter\n")
	out.WriteString(fmt.Sprintf("%s_sum %.6f\n", name, value.Sum))
	out.WriteString("# HELP " + name + "_count " + help + "\n")
	out.WriteString("# TYPE " + name + "_count counter\n")
	out.WriteString(fmt.Sprintf("%s_count %d\n", name, value.Count))
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(body []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(body)
}
