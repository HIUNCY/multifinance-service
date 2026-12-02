package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/hiuncy/multifinance-service/internal/domain"
)

// Metrics holds Prometheus collectors registered on an isolated registry for proactive observability.
type Metrics struct {
	registry                 *prometheus.Registry
	httpRequestsTotal        *prometheus.CounterVec
	httpRequestDur           *prometheus.HistogramVec
	transactionsTotal        *prometheus.CounterVec
	installmentPaymentsTotal *prometheus.CounterVec
}

// New creates a Metrics instance backed by an isolated prometheus.Registry.
func New() *Metrics {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	httpRequestsTotal := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total number of HTTP requests handled by route template and status code.",
		},
		[]string{"method", "path", "status"},
	)

	httpRequestDur := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency distribution in seconds by route template.",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"method", "path"},
	)

	transactionsTotal := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "multifinance_transactions_total",
			Help: "Total financing transactions processed by sales channel and outcome status.",
		},
		[]string{"channel", "status"},
	)

	installmentPaymentsTotal := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "multifinance_installment_payments_total",
			Help: "Total installment repayment attempts processed by outcome status.",
		},
		[]string{"status"},
	)

	reg.MustRegister(httpRequestsTotal, httpRequestDur, transactionsTotal, installmentPaymentsTotal)

	return &Metrics{
		registry:                 reg,
		httpRequestsTotal:        httpRequestsTotal,
		httpRequestDur:           httpRequestDur,
		transactionsTotal:        transactionsTotal,
		installmentPaymentsTotal: installmentPaymentsTotal,
	}
}

// ObserveHTTPRequest records HTTP request count and duration using bounded route labels.
func (m *Metrics) ObserveHTTPRequest(method, routePath string, statusCode int, duration time.Duration) {
	if routePath == "" {
		routePath = "unmatched"
	}
	m.httpRequestsTotal.WithLabelValues(method, routePath, strconv.Itoa(statusCode)).Inc()
	m.httpRequestDur.WithLabelValues(method, routePath).Observe(duration.Seconds())
}

// RecordTransaction increments the business transaction counter (implements usecase.TransactionMetricsRecorder).
func (m *Metrics) RecordTransaction(channel domain.Channel, status string) {
	m.transactionsTotal.WithLabelValues(string(channel), status).Inc()
}

// RecordInstallmentPayment increments the installment repayment counter (implements usecase.InstallmentMetricsRecorder).
func (m *Metrics) RecordInstallmentPayment(status string) {
	m.installmentPaymentsTotal.WithLabelValues(status).Inc()
}

// Handler returns the HTTP handler serving Prometheus metrics exposition format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}
