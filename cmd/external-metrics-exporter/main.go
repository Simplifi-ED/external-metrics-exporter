package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/omnivya/external-metrics-exporter/internal/api"
	"github.com/omnivya/external-metrics-exporter/internal/azure"
	"github.com/omnivya/external-metrics-exporter/internal/azure/cluster"
	"github.com/omnivya/external-metrics-exporter/internal/azure/identity"
	"github.com/omnivya/external-metrics-exporter/internal/azure/inventory"
	"github.com/omnivya/external-metrics-exporter/internal/azure/monitor"
	"github.com/omnivya/external-metrics-exporter/internal/azure/privateendpoint"
	"github.com/omnivya/external-metrics-exporter/internal/blast"
	"github.com/omnivya/external-metrics-exporter/internal/capacity"
	"github.com/omnivya/external-metrics-exporter/internal/config"
	"github.com/omnivya/external-metrics-exporter/internal/engine"
	"github.com/omnivya/external-metrics-exporter/internal/events"
	otlpexport "github.com/omnivya/external-metrics-exporter/internal/export/otlp"
	promexport "github.com/omnivya/external-metrics-exporter/internal/export/prometheus"
	"github.com/omnivya/external-metrics-exporter/internal/health"
	"github.com/omnivya/external-metrics-exporter/internal/k8s"
	"github.com/omnivya/external-metrics-exporter/internal/metrics"
	"github.com/omnivya/external-metrics-exporter/internal/normalize"
	"github.com/omnivya/external-metrics-exporter/internal/privacy"
	"github.com/omnivya/external-metrics-exporter/internal/probe"
	"github.com/omnivya/external-metrics-exporter/internal/provider"
	"github.com/omnivya/external-metrics-exporter/internal/provider/mockcloud"
	"github.com/omnivya/external-metrics-exporter/internal/quota"
	runtimeobs "github.com/omnivya/external-metrics-exporter/internal/runtime"
	"github.com/omnivya/external-metrics-exporter/internal/scheduler"
	"github.com/omnivya/external-metrics-exporter/internal/store"
)

func main() {
	var configPath string
	flag.StringVar(&configPath, "config", "config.example.yaml", "Path to config file")
	flag.Parse()

	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	gate, err := privacy.NewGate(cfg.Privacy.Mode)
	if err != nil {
		log.Fatalf("privacy init: %v", err)
	}

	st, err := store.Open(cfg.Store.Path)
	if err != nil {
		log.Fatalf("store open: %v", err)
	}
	defer func() {
		_ = st.Close()
	}()
	_ = st.SetState("booted_at", time.Now().UTC().Format(time.RFC3339))

	reg := prometheus.NewRegistry()
	m := metrics.New()
	m.MustRegister(reg)
	m.ConfigLoaded.Set(1)
	eventBus := events.NewBus(st, 1000)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	var jobs []scheduler.Job
	tenantID := cfg.Kubernetes.TenantID
	if tenantID == "" {
		tenantID = "default"
	}
	clusterID := cfg.Kubernetes.ClusterID
	if clusterID == "" {
		clusterID = "local"
	}

	confidenceEng := &engine.ConfidenceEngine{
		Store: st,
		Thresholds: engine.Thresholds{
			Confirmed: cfg.Confidence.ConfirmedThreshold,
			Active:    cfg.Confidence.ActiveThreshold,
			Candidate: cfg.Confidence.CandidateThreshold,
		},
	}

	runtimeProc := &runtimeobs.Processor{
		Store:              st,
		TenantID:           tenantID,
		ClusterID:          clusterID,
		ActiveThreshold:    cfg.Confidence.ActiveThreshold,
		DNSEvidenceTTL:     cfg.Runtime.DNSEvidenceTTL,
		NetworkEvidenceTTL: cfg.Runtime.NetworkEvidenceTTL,
		Confidence:         confidenceEng,
	}

	if cfg.Kubernetes.Enabled {
		k8sClient, err := k8s.NewClient(cfg.Kubernetes.Kubeconfig, cfg.Kubernetes.InCluster)
		if err != nil {
			log.Fatalf("kubernetes client: %v", err)
		}
		eng := &engine.Engine{
			Store:       st,
			TenantID:    cfg.Kubernetes.TenantID,
			ClusterID:   cfg.Kubernetes.ClusterID,
			ClusterName: cfg.Kubernetes.ClusterName,
			Confidence:  confidenceEng,
		}
		runDiscovery := func(runCtx context.Context) {
			if err := eng.Run(runCtx, k8sClient); err != nil {
				log.Printf("kubernetes discovery failed: %v", gate.Redact(err.Error()))
				return
			}
			workloads, err := st.ListWorkloads(cfg.Kubernetes.TenantID, true)
			if err == nil {
				m.WorkloadsDiscovered.Set(float64(len(workloads)))
			}
		}
		jobs = append(jobs, scheduler.Job{
			Name:     "kubernetes-discovery",
			Interval: cfg.Discovery.KubernetesInterval,
			Run:      func(runCtx context.Context) { runDiscovery(runCtx) },
		})
		runDiscovery(ctx)
	}

	if cfg.Providers.Azure.Enabled {
		querier, err := azure.NewLiveQuerier(nil)
		if err != nil {
			log.Printf("azure client init failed (inventory disabled): %v", gate.Redact(err.Error()))
		} else {
			log.Printf("azure auth mode: %s", querier.AuthMode())
			inv := &inventory.Engine{
				Store:         st,
				Querier:       querier,
				TenantID:      tenantID,
				Subscriptions: cfg.Providers.Azure.Subscriptions,
			}
			pe := &privateendpoint.Engine{
				Store:    st,
				Querier:  querier,
				TenantID: tenantID,
			}
			cl := &cluster.Engine{
				Store:         st,
				Querier:       querier,
				TenantID:      tenantID,
				ClusterID:     clusterID,
				AKSResourceID: cfg.Providers.Azure.AKSResourceID,
			}
			idEng := &identity.Engine{
				Store:      st,
				Querier:    querier,
				TenantID:   tenantID,
				ClusterID:  clusterID,
				Confidence: confidenceEng,
			}
			runAzureInventory := func(runCtx context.Context) {
				res, err := inv.Run(runCtx)
				if err != nil {
					log.Printf("azure inventory failed: %v", gate.Redact(err.Error()))
					return
				}
				log.Printf("azure inventory: discovered=%d deleted=%d scopeErrors=%d", res.Discovered, res.Deleted, len(res.ScopeErrors))
			}
			runPE := func(runCtx context.Context) {
				res, err := pe.Run(runCtx)
				if err != nil {
					log.Printf("private endpoint resolution failed: %v", gate.Redact(err.Error()))
					return
				}
				log.Printf("private endpoint resolution: resolved=%d unresolved=%d errors=%d", res.Resolved, res.Unresolved, res.Errors)
			}
			runCluster := func(runCtx context.Context) {
				res, err := cl.Run(runCtx)
				if err != nil {
					log.Printf("cluster infrastructure discovery failed: %v", gate.Redact(err.Error()))
					return
				}
				log.Printf("cluster infrastructure: resources=%d", res.Resources)
			}
			runIdentity := func(runCtx context.Context) {
				res, err := idEng.Run(runCtx)
				if err != nil {
					log.Printf("identity discovery failed: %v", gate.Redact(err.Error()))
					return
				}
				log.Printf("identity discovery: resolved=%d unresolved=%d authorized=%d errors=%d", res.Resolved, res.Unresolved, res.Authorized, res.Errors)
			}

			capEng := &capacity.Engine{Store: st, TenantID: tenantID}
			quotaEng := &quota.Engine{
				Store: st, TenantID: tenantID, Subscriptions: cfg.Providers.Azure.Subscriptions,
				Provider: &quota.FakeProvider{},
			}
			runCapacity := func(context.Context) {
				res, err := capEng.Run(time.Now().UTC())
				if err != nil {
					log.Printf("capacity enrichment failed: %v", err)
					return
				}
				log.Printf("capacity enrichment: enriched=%d unknown=%d", res.Enriched, res.Unknown)
			}
			runQuota := func(runCtx context.Context) {
				res, err := quotaEng.Run(runCtx, time.Now().UTC())
				if err != nil {
					log.Printf("quota discovery failed: %v", gate.Redact(err.Error()))
					return
				}
				log.Printf("quota discovery: updated=%d unknown=%d", res.Updated, res.Unknown)
			}

			metricsClient, err := monitor.NewLiveClient(nil)
			if err != nil {
				log.Printf("azure monitor client init failed (collection disabled): %v", gate.Redact(err.Error()))
			} else {
				monEng := &monitor.Engine{
					Store: st, Client: metricsClient, TenantID: tenantID,
					DefinitionTTL: cfg.Discovery.MetricDefinitionInterval,
					Lookback:      cfg.Collection.Lookback,
					BatchSize:     cfg.Collection.BatchSize,
					MaxRetries:    cfg.Collection.MaxRetries,
					Metrics:       m,
				}
				runMetricDefs := func(runCtx context.Context) {
					res, err := monEng.DiscoverDefinitions(runCtx)
					if err != nil {
						log.Printf("metric definition discovery failed: %v", gate.Redact(err.Error()))
						return
					}
					log.Printf("metric definitions: refreshed=%d cached=%d unsupported=%d errors=%d", res.Refreshed, res.Cached, res.Unsupported, res.Errors)
				}
				runCollect := func(runCtx context.Context) {
					res, err := monEng.Collect(runCtx)
					if err != nil {
						log.Printf("metric collection failed: %v", gate.Redact(err.Error()))
						return
					}
					log.Printf("metric collection: collected=%d skipped=%d failed=%d throttled=%d batches=%d", res.Collected, res.Skipped, res.Failed, res.Throttled, res.Batches)
				}
				jobs = append(jobs,
					scheduler.Job{Name: "azure-metric-definitions", Interval: cfg.Discovery.MetricDefinitionInterval, Run: runMetricDefs},
					scheduler.Job{Name: "azure-metric-collection", Interval: cfg.Collection.Interval, Run: runCollect},
				)
				runMetricDefs(ctx)
				runCollect(ctx)
			}

			jobs = append(jobs,
				scheduler.Job{Name: "azure-inventory", Interval: cfg.Discovery.CloudInventoryInterval, Run: runAzureInventory},
				scheduler.Job{Name: "azure-private-endpoints", Interval: cfg.Discovery.PrivateEndpointInterval, Run: runPE},
				scheduler.Job{Name: "azure-cluster-infra", Interval: cfg.Discovery.CloudInventoryInterval, Run: runCluster},
				scheduler.Job{Name: "azure-identity", Interval: cfg.Discovery.IdentityInterval, Run: runIdentity},
				scheduler.Job{Name: "capacity-enrichment", Interval: cfg.Discovery.CloudInventoryInterval, Run: runCapacity},
				scheduler.Job{Name: "quota-discovery", Interval: cfg.Discovery.CloudInventoryInterval, Run: runQuota},
			)
			runAzureInventory(ctx)
			runPE(ctx)
			runCluster(ctx)
			runIdentity(ctx)
			runCapacity(ctx)
			runQuota(ctx)
		}
	}

	var providerEng *provider.Engine
	runNormalize := func() {
		normEng := &normalize.Engine{
			Store: st, TenantID: tenantID,
			Budget: normalize.Budget{
				MaxPerResource: cfg.Cardinality.MaxSeriesPerResource,
				MaxGlobal:      cfg.Cardinality.MaxSeriesGlobal,
			},
		}
		if res, err := normEng.Run(); err != nil {
			log.Printf("signal normalization failed: %v", err)
		} else {
			log.Printf("signal normalization: resources=%d signals=%d dropped=%d cardinalityLimited=%d", res.Resources, res.Signals, res.Dropped, res.CardinalityLimited)
		}
	}

	if cfg.Providers.External.Enabled {
		reg := provider.DefaultRegistry()
		if os.Getenv("EME_ENABLE_MOCKCLOUD") == "1" {
			reg = provider.WithMockcloud(reg, mockcloud.New())
			log.Printf("provider registry: mockcloud example adapter enabled (EME_ENABLE_MOCKCLOUD=1)")
		}
		providerEng = &provider.Engine{
			Store: st, Registry: reg, TenantID: tenantID,
		}
		runProviderClassify := func(runCtx context.Context) {
			res, err := providerEng.ClassifyEndpoints(runCtx)
			if err != nil {
				log.Printf("provider classify failed: %v", gate.Redact(err.Error()))
				return
			}
			log.Printf("provider classify: matched=%d known=%d generic=%d errors=%d", res.Matched, res.Known, res.Generic, res.Errors)
		}
		runProviderCollect := func(runCtx context.Context) {
			res, err := providerEng.CollectAdapters(runCtx)
			if err != nil {
				log.Printf("provider collect failed: %v", gate.Redact(err.Error()))
				return
			}
			log.Printf("provider collect: collected=%d errors=%d", res.Collected, res.Errors)
		}
		jobs = append(jobs,
			scheduler.Job{Name: "provider-classify", Interval: cfg.Discovery.KubernetesInterval, Run: runProviderClassify},
			scheduler.Job{Name: "provider-collect", Interval: cfg.Collection.Interval, Run: runProviderCollect},
		)
		runProviderClassify(ctx)
		runProviderCollect(ctx)

		if cfg.Providers.External.Probe.Enabled {
			probeEng := &probe.Engine{
				Store: st, TenantID: tenantID,
				Timeout:       cfg.Providers.External.Probe.Timeout,
				MaxConcurrent: cfg.Providers.External.Probe.MaxConcurrent,
			}
			runProbe := func(runCtx context.Context) {
				res, err := probeEng.Run(runCtx)
				if err != nil {
					log.Printf("endpoint probe failed: %v", gate.Redact(err.Error()))
					return
				}
				log.Printf("endpoint probe: probed=%d ok=%d failed=%d skipped=%d samples=%d", res.Probed, res.OK, res.Failed, res.Skipped, res.Samples)
				if res.Samples > 0 {
					runNormalize()
				}
			}
			jobs = append(jobs, scheduler.Job{Name: "endpoint-probe", Interval: cfg.Collection.Interval, Run: runProbe})
			runProbe(ctx)
		}
	}

	var otlpExp *otlpexport.Exporter
	if cfg.Export.OTLP.Enabled {
		if cfg.Export.OTLP.Endpoint == "" {
			log.Printf("otlp export enabled but endpoint empty; skipping")
		} else {
			otlpExp = otlpexport.NewExporter(st, tenantID, &otlpexport.HTTPSender{Endpoint: cfg.Export.OTLP.Endpoint}, cfg.Export.OTLP.MaxQueueSize, cfg.Collection.MaxRetries)
			jobs = append(jobs,
				scheduler.Job{
					Name:     "otlp-export",
					Interval: cfg.Collection.Interval,
					Run: func(runCtx context.Context) {
						if err := otlpExp.Export(runCtx); err != nil {
							log.Printf("otlp export failed (queued=%d): %v", otlpExp.QueueLen(), gate.Redact(err.Error()))
						}
					},
				},
				scheduler.Job{
					Name:     "otlp-retry",
					Interval: cfg.Discovery.KubernetesInterval,
					Run: func(runCtx context.Context) {
						if err := otlpExp.Retry(runCtx); err != nil {
							log.Printf("otlp retry failed: %v", gate.Redact(err.Error()))
						}
					},
				},
			)
		}
	}

	jobs = append(jobs,
		scheduler.Job{
			Name:     "confidence-reconcile",
			Interval: cfg.Discovery.KubernetesInterval,
			Run: func(context.Context) {
				n, err := confidenceEng.ReconcileTenant(tenantID, time.Now().UTC())
				if err != nil {
					log.Printf("confidence reconcile failed: %v", err)
					return
				}
				if n > 0 {
					log.Printf("confidence reconcile: updated=%d", n)
				}
			},
		},
		scheduler.Job{
			Name:     "signal-normalization",
			Interval: cfg.Collection.Interval,
			Run: func(context.Context) { runNormalize() },
		},
		scheduler.Job{
			Name:     "health-evaluation",
			Interval: cfg.Collection.Interval,
			Run: func(context.Context) {
				hEng := &health.Engine{Store: st, TenantID: tenantID, Bus: eventBus}
				res, err := hEng.Run()
				if err != nil {
					log.Printf("health evaluation failed: %v", err)
					return
				}
				log.Printf("health evaluation: evaluated=%d changed=%d", res.Evaluated, res.Changed)
			},
		},
		scheduler.Job{
			Name:     "event-retry",
			Interval: cfg.Discovery.KubernetesInterval,
			Run: func(context.Context) {
				n, err := eventBus.RetryUnpublished()
				if err != nil {
					log.Printf("event retry failed: %v", err)
					return
				}
				if n > 0 {
					log.Printf("event retry: published=%d", n)
				}
			},
		},
		scheduler.Job{
			Name:     "runtime-evidence-expiration",
			Interval: cfg.Discovery.KubernetesInterval,
			Run: func(context.Context) {
				if err := runtimeProc.ExpireStale(time.Now().UTC()); err != nil {
					log.Printf("runtime evidence expiration failed: %v", err)
				}
			},
		},
		scheduler.Job{
			Name:     "store-heartbeat",
			Interval: cfg.Discovery.KubernetesInterval,
			Run: func(context.Context) {
				_ = st.SetState("heartbeat", time.Now().UTC().Format(time.RFC3339))
				if eps, err := st.ListEndpoints(tenantID, true); err == nil {
					m.EndpointsDiscovered.Set(float64(len(eps)))
				}
				if wls, err := st.ListWorkloads(tenantID, true); err == nil {
					m.WorkloadsDiscovered.Set(float64(len(wls)))
				}
			},
		},
	)

	s := scheduler.New(jobs)
	s.Start(ctx)

	startedAt := time.Now().UTC()

	dbReady := func() bool {
		err := st.Ping()
		if err == nil {
			m.DBUp.Set(1)
			return true
		}
		m.DBUp.Set(0)
		return false
	}

	workloadsHandler := api.WorkloadsHandler{Store: st, TenantID: tenantID}
	runtimeHandler := api.RuntimeIngestHandler{Processor: runtimeProc, Metrics: m}
	resourcesHandler := api.ResourcesHandler{Store: st, TenantID: tenantID}
	depsHandler := api.DependenciesHandler{Store: st, TenantID: tenantID, Confidence: confidenceEng}
	identitiesHandler := api.IdentitiesHandler{Store: st, TenantID: tenantID}
	metricsAPI := api.MetricsHandler{Store: st, TenantID: tenantID}
	quotasHandler := api.QuotasHandler{Store: st, TenantID: tenantID}
	signalsHandler := api.SignalsHandler{Store: st, TenantID: tenantID}
	queryHandler := api.QueryHandler{Store: st, TenantID: tenantID, Blast: &blast.Engine{Store: st, TenantID: tenantID}}
	eventsHandler := api.EventsHandler{Store: st, TenantID: tenantID}
	providerHandler := api.ProviderTelemetryHandler{Engine: providerEng, Normalize: runNormalize}

	if cfg.Export.Prometheus.Enabled {
		reg.MustRegister(promexport.NewCollector(st, tenantID))
	}

	appMux := http.NewServeMux()
	appMux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		if !dbReady() {
			http.Error(w, "degraded", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	appMux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !dbReady() {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ready"))
	})
	appMux.Handle("/v1/health", api.HealthHandler(startedAt, cfg, dbReady))
	appMux.HandleFunc("/v1/config", func(w http.ResponseWriter, _ *http.Request) {
		payload, _ := json.Marshal(cfg)
		if err := gate.RejectIfSensitive(string(payload)); err != nil {
			http.Error(w, "privacy policy violation", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	})
	appMux.HandleFunc("/v1/workloads", workloadsHandler.ServeHTTP)
	appMux.HandleFunc("/v1/workloads/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/workloads/") {
			workloadsHandler.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
	appMux.HandleFunc("/v1/runtime/events", runtimeHandler.ServeHTTP)
	appMux.HandleFunc("/v1/resources", resourcesHandler.ServeHTTP)
	appMux.HandleFunc("/v1/resources/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/metrics") || strings.HasSuffix(r.URL.Path, "/capacity") || strings.HasSuffix(r.URL.Path, "/telemetry") {
			metricsAPI.ServeHTTP(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/workloads") {
			queryHandler.ServeHTTP(w, r)
			return
		}
		resourcesHandler.ServeHTTP(w, r)
	})
	appMux.HandleFunc("/v1/dependencies", depsHandler.ServeHTTP)
	appMux.HandleFunc("/v1/dependencies/", depsHandler.ServeHTTP)
	appMux.HandleFunc("/v1/identities", identitiesHandler.ServeHTTP)
	appMux.HandleFunc("/v1/identities/", identitiesHandler.ServeHTTP)
	appMux.HandleFunc("/v1/quotas", quotasHandler.ServeHTTP)
	appMux.HandleFunc("/v1/signals", signalsHandler.ServeHTTP)
	appMux.HandleFunc("/v1/dependency-health", queryHandler.ServeHTTP)
	appMux.HandleFunc("/v1/dependency-health/", queryHandler.ServeHTTP)
	appMux.HandleFunc("/v1/blast-radius/", queryHandler.ServeHTTP)
	appMux.HandleFunc("/v1/events", eventsHandler.ServeHTTP)
	appMux.HandleFunc("/v1/providers/passive-red", providerHandler.ServeHTTP)
	appMux.HandleFunc("/v1/providers/rate-limit", providerHandler.ServeHTTP)

	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))

	appSrv := &http.Server{
		Addr:         cfg.Server.HTTPAddress,
		Handler:      appMux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}
	metricsSrv := &http.Server{
		Addr:         cfg.Server.MetricsAddress,
		Handler:      metricsMux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("%s", gate.Redact(fmt.Sprintf("http listening on %s", cfg.Server.HTTPAddress)))
		if err := appSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("http server error: %v", err)
			cancel()
		}
	}()
	go func() {
		log.Printf("%s", gate.Redact(fmt.Sprintf("metrics listening on %s", cfg.Server.MetricsAddress)))
		if err := metricsSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("metrics server error: %v", err)
			cancel()
		}
	}()

	<-ctx.Done()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = appSrv.Shutdown(shutdownCtx)
	_ = metricsSrv.Shutdown(shutdownCtx)
}
