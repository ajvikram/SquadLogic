package agents

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/squadlogic/squadlogic/internal/core"
)

// PerformanceProfiler runs HTTP load tests and profiles response times.
type PerformanceProfiler struct {
	BaseAgent
}

// NewPerformanceProfiler creates a PerformanceProfiler agent.
func NewPerformanceProfiler(eventBus *core.EventBus, deps *Deps) *PerformanceProfiler {
	return &PerformanceProfiler{
		BaseAgent: NewBaseAgent(
			"PerformanceProfiler",
			"HTTP load testing and response time profiling for target endpoints",
			[]string{"load_test", "latency_profile", "throughput_test", "endpoint_soak"},
			eventBus,
			deps,
		),
	}
}

// loadTestResult holds aggregated load test results.
type loadTestResult struct {
	URL             string        `json:"url"`
	Method          string        `json:"method"`
	TotalRequests   int           `json:"total_requests"`
	SuccessCount    int           `json:"success_count"`
	FailCount       int           `json:"fail_count"`
	MeanLatencyMs   float64       `json:"mean_latency_ms"`
	P50LatencyMs    float64       `json:"p50_latency_ms"`
	P95LatencyMs    float64       `json:"p95_latency_ms"`
	P99LatencyMs    float64       `json:"p99_latency_ms"`
	MaxLatencyMs    float64       `json:"max_latency_ms"`
	MinLatencyMs    float64       `json:"min_latency_ms"`
	RequestsPerSec  float64       `json:"requests_per_sec"`
	Duration        time.Duration `json:"duration_ms"`
	StatusCodes     map[int]int   `json:"status_codes"`
	ErrorMessages   []string      `json:"errors,omitempty"`
}

func (p *PerformanceProfiler) Execute(ctx context.Context, job *core.Job) (*core.Result, error) {
	p.setStatus(core.AgentStatusRunning)
	defer p.setStatus(core.AgentStatusIdle)

	action, _ := job.Params["action"].(string)
	url, _ := job.Params["url"].(string)
	method, _ := job.Params["method"].(string)
	body, _ := job.Params["body"].(string)
	concurrency, _ := job.Params["concurrency"].(float64)
	requestCount, _ := job.Params["requests"].(float64)
	durationSec, _ := job.Params["duration_sec"].(float64)
	headersRaw, _ := job.Params["headers"].(map[string]interface{})

	if action == "" {
		action = "load_test"
	}
	if method == "" {
		method = "GET"
	}
	if concurrency < 1 {
		concurrency = 10
	}
	if requestCount < 1 && durationSec < 1 {
		requestCount = 100
	}
	// Safety caps
	if concurrency > 200 {
		concurrency = 200
	}
	if requestCount > 10000 {
		requestCount = 10000
	}
	if durationSec > 300 {
		durationSec = 300
	}

	headers := make(map[string]string)
	for k, v := range headersRaw {
		if s, ok := v.(string); ok {
			headers[k] = s
		}
	}

	if url == "" {
		return p.failResult(job, fmt.Errorf("url parameter is required"))
	}

	p.emitProgress(ctx, 0.1, fmt.Sprintf("PerformanceProfiler: %s %s × %.0f @ %.0f workers", method, url, requestCount, concurrency))

	var result loadTestResult
	switch action {
	case "load_test", "throughput_test":
		result = p.runLoadTest(ctx, url, method, body, headers, int(concurrency), int(requestCount), time.Duration(durationSec)*time.Second)
	case "latency_profile":
		// Single-threaded latency profiling — detailed per-request timing
		result = p.runLoadTest(ctx, url, method, body, headers, 1, int(requestCount), 0)
	case "endpoint_soak":
		// Low concurrency, longer duration
		if durationSec < 1 {
			durationSec = 60
		}
		result = p.runLoadTest(ctx, url, method, body, headers, int(concurrency), 0, time.Duration(durationSec)*time.Second)
	}

	p.emitProgress(ctx, 1.0, fmt.Sprintf("PerformanceProfiler: done — %.1f req/s, mean %.1fms", result.RequestsPerSec, result.MeanLatencyMs))

	data := map[string]interface{}{
		"action":          action,
		"url":             result.URL,
		"method":          result.Method,
		"total_requests":  result.TotalRequests,
		"success_count":   result.SuccessCount,
		"fail_count":      result.FailCount,
		"mean_latency_ms": result.MeanLatencyMs,
		"p50_latency_ms":  result.P50LatencyMs,
		"p95_latency_ms":  result.P95LatencyMs,
		"p99_latency_ms":  result.P99LatencyMs,
		"max_latency_ms":  result.MaxLatencyMs,
		"min_latency_ms":  result.MinLatencyMs,
		"requests_per_sec": result.RequestsPerSec,
		"duration_ms":     result.Duration.Milliseconds(),
		"status_codes":    result.StatusCodes,
	}
	if len(result.ErrorMessages) > 0 {
		if len(result.ErrorMessages) > 10 {
			result.ErrorMessages = result.ErrorMessages[:10]
		}
		data["errors"] = result.ErrorMessages
	}

	st := core.AgentStatusSuccess
	if result.FailCount > result.SuccessCount {
		st = core.AgentStatusFailed
	}

	return &core.Result{
		ID:          uuid.New().String(),
		JobID:       job.ID,
		AgentName:   p.name,
		Status:      st,
		Data:        data,
		CompletedAt: time.Now(),
	}, nil
}

func (p *PerformanceProfiler) runLoadTest(ctx context.Context, url, method, body string, headers map[string]string, concurrency, maxRequests int, duration time.Duration) loadTestResult {
	result := loadTestResult{
		URL:         url,
		Method:      method,
		StatusCodes: make(map[int]int),
		MinLatencyMs: 1<<63 - 1,
	}

	client := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxIdleConnsPerHost: concurrency,
			MaxConnsPerHost:     concurrency,
			IdleConnTimeout:     90 * time.Second,
		},
	}

	var (
		latencies []float64
		mu        sync.Mutex
		sent      int64
	)

	// Determine stop condition: request count or duration
	testCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	if duration > 0 {
		testCtx, cancel = context.WithTimeout(ctx, duration)
		defer cancel()
	}

	start := time.Now()
	var wg sync.WaitGroup

	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if maxRequests > 0 {
					n := atomic.AddInt64(&sent, 1)
					if int(n) > maxRequests {
						return
					}
				}
				select {
				case <-testCtx.Done():
					return
				default:
				}

				reqStart := time.Now()
				var bodyReader io.Reader
				if body != "" {
					bodyReader = strings.NewReader(body)
				}
				req, err := http.NewRequestWithContext(testCtx, method, url, bodyReader)
				if err != nil {
					mu.Lock()
					result.FailCount++
					result.ErrorMessages = append(result.ErrorMessages, err.Error())
					mu.Unlock()
					continue
				}
				for k, v := range headers {
					req.Header.Set(k, v)
				}

				resp, err := client.Do(req)
				latency := time.Since(reqStart)
				latMs := float64(latency.Microseconds()) / 1000.0

				mu.Lock()
				result.TotalRequests++
				latencies = append(latencies, latMs)
				if latMs > result.MaxLatencyMs {
					result.MaxLatencyMs = latMs
				}
				if latMs < result.MinLatencyMs {
					result.MinLatencyMs = latMs
				}
				if err != nil {
					result.FailCount++
					if len(result.ErrorMessages) < 20 {
						result.ErrorMessages = append(result.ErrorMessages, err.Error())
					}
				} else {
					result.StatusCodes[resp.StatusCode]++
					if resp.StatusCode < 400 {
						result.SuccessCount++
					} else {
						result.FailCount++
					}
					resp.Body.Close()
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	result.Duration = time.Since(start)

	// Calculate percentiles
	if len(latencies) > 0 {
		// Sort for percentiles
		sortFloat64s(latencies)
		total := 0.0
		for _, l := range latencies {
			total += l
		}
		result.MeanLatencyMs = total / float64(len(latencies))
		result.P50LatencyMs = latencies[len(latencies)*50/100]
		result.P95LatencyMs = latencies[len(latencies)*95/100]
		idx99 := len(latencies) * 99 / 100
		if idx99 >= len(latencies) {
			idx99 = len(latencies) - 1
		}
		result.P99LatencyMs = latencies[idx99]
	}
	if result.MinLatencyMs > result.MaxLatencyMs {
		result.MinLatencyMs = 0
	}
	if result.Duration > 0 {
		result.RequestsPerSec = float64(result.TotalRequests) / result.Duration.Seconds()
	}

	return result
}

func sortFloat64s(a []float64) {
	// Simple insertion sort — sufficient for typical load test sample sizes
	for i := 1; i < len(a); i++ {
		key := a[i]
		j := i - 1
		for j >= 0 && a[j] > key {
			a[j+1] = a[j]
			j--
		}
		a[j+1] = key
	}
}

func (p *PerformanceProfiler) failResult(job *core.Job, err error) (*core.Result, error) {
	return &core.Result{
		ID:          uuid.New().String(),
		JobID:       job.ID,
		AgentName:   p.name,
		Status:      core.AgentStatusFailed,
		Data:        map[string]interface{}{"error": err.Error()},
		CompletedAt: time.Now(),
	}, nil
}
