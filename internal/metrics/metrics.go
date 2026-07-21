package metrics

import "github.com/prometheus/client_golang/prometheus"

type Registry struct {
	ConfigLoaded            prometheus.Gauge
	DBUp                    prometheus.Gauge
	WorkloadsDiscovered     prometheus.Gauge
	EndpointsDiscovered     prometheus.Gauge
	RuntimeEventsAccepted   prometheus.Counter
	RuntimeEventsUnresolved prometheus.Counter
	RuntimeEventsErrors     prometheus.Counter
	MetricDefsFetched       prometheus.Counter
	MetricDefsCacheHit      prometheus.Counter
	MetricCollectionOK      prometheus.Counter
	MetricCollectionFail    prometheus.Counter
	MetricThrottled         prometheus.Counter
}

func New() *Registry {
	return &Registry{
		ConfigLoaded: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "omnivya_config_loaded",
			Help: "Whether Omnivya observer configuration is loaded.",
		}),
		DBUp: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "omnivya_store_up",
			Help: "Whether Omnivya observer store is reachable.",
		}),
		WorkloadsDiscovered: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "omnivya_workloads_discovered",
			Help: "Number of active discovered workloads.",
		}),
		EndpointsDiscovered: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "omnivya_endpoints_discovered",
			Help: "Number of active discovered endpoints.",
		}),
		RuntimeEventsAccepted: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "omnivya_runtime_events_accepted_total",
			Help: "Runtime DNS/flow events successfully correlated.",
		}),
		RuntimeEventsUnresolved: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "omnivya_runtime_events_unresolved_total",
			Help: "Runtime events that could not be mapped to a pod/workload.",
		}),
		RuntimeEventsErrors: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "omnivya_runtime_events_errors_total",
			Help: "Runtime event processing errors.",
		}),
		MetricDefsFetched: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "omnivya_metric_definitions_fetched_total",
			Help: "Azure Monitor metric definition fetches.",
		}),
		MetricDefsCacheHit: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "omnivya_metric_definitions_cache_hits_total",
			Help: "Metric definition cache hits.",
		}),
		MetricCollectionOK: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "omnivya_metric_collection_success_total",
			Help: "Successful metric sample collections.",
		}),
		MetricCollectionFail: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "omnivya_metric_collection_failures_total",
			Help: "Failed metric sample collections.",
		}),
		MetricThrottled: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "omnivya_metric_collection_throttled_total",
			Help: "Azure Monitor throttling responses during collection.",
		}),
	}
}

func (r *Registry) MustRegister(registerer prometheus.Registerer) {
	registerer.MustRegister(
		r.ConfigLoaded,
		r.DBUp,
		r.WorkloadsDiscovered,
		r.EndpointsDiscovered,
		r.RuntimeEventsAccepted,
		r.RuntimeEventsUnresolved,
		r.RuntimeEventsErrors,
		r.MetricDefsFetched,
		r.MetricDefsCacheHit,
		r.MetricCollectionOK,
		r.MetricCollectionFail,
		r.MetricThrottled,
	)
}

func (r *Registry) IncDefinitionsFetched(n float64)  { r.MetricDefsFetched.Add(n) }
func (r *Registry) IncDefinitionsCacheHit(n float64) { r.MetricDefsCacheHit.Add(n) }
func (r *Registry) IncCollectionSuccess(n float64)   { r.MetricCollectionOK.Add(n) }
func (r *Registry) IncCollectionFailure(n float64)   { r.MetricCollectionFail.Add(n) }
func (r *Registry) IncThrottled(n float64)           { r.MetricThrottled.Add(n) }
