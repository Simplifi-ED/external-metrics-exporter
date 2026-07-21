@phase-0 @phase-7
Feature: Observer self-monitoring
  As a platform operator
  I want the observer itself monitored
  So that missing telemetry is detectable

  @phase-7
  Scenario: Expose discovery metrics
    When internal metrics are scraped
    Then the following must be available:
      | metric                                    |
      | omnivya_clusters_discovered              |
      | omnivya_workloads_discovered             |
      | omnivya_resources_discovered             |
      | omnivya_endpoints_discovered             |
      | omnivya_dependencies_active              |
      | omnivya_dependencies_candidate           |
      | omnivya_dependencies_unresolved          |
      | omnivya_discovery_cycle_duration_seconds |
      | omnivya_discovery_errors_total           |

  @phase-7
  Scenario: Expose collection metrics
    When internal metrics are scraped
    Then the following must be available:
      | metric                                |
      | omnivya_metric_requests_total          |
      | omnivya_metric_request_errors_total    |
      | omnivya_metric_throttled_total         |
      | omnivya_metric_series_exported_total   |
      | omnivya_metric_series_dropped_total    |
      | omnivya_collection_lag_seconds         |

  @phase-7
  Scenario: Expose graph metrics
    When internal metrics are scraped
    Then graph reconciliation duration must be available
    And unresolved endpoint count must be available
    And relationship confidence distributions must be available

  @phase-7
  Scenario: Expose provider adapter metrics
    When internal metrics are scraped
    Then adapter requests, failures and durations must be available
