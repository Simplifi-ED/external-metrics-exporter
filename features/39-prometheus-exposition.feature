@phase-7
Feature: Prometheus metric exposition
  As a metrics backend
  I want normalized dependency metrics
  So that they can be stored and queried

  Scenario: Expose normalized signals
    Given normalized dependency signals exist
    When the metrics endpoint is scraped
    Then the following metrics must be available:
      | metric                                    |
      | omnivya_dependency_requests_total        |
      | omnivya_dependency_errors_total          |
      | omnivya_dependency_latency_seconds       |
      | omnivya_dependency_utilization_ratio     |
      | omnivya_dependency_saturation_ratio      |
      | omnivya_dependency_capacity_remaining    |
      | omnivya_dependency_quota_remaining_ratio |
      | omnivya_dependency_health                |

  Scenario: Expose dependency metadata labels
    Given a dependency is associated with a workload
    When metrics are exported
    Then supported labels must include:
      | label               |
      | tenant_id           |
      | cluster             |
      | namespace           |
      | workload            |
      | workload_kind       |
      | dependency_id       |
      | dependency_type     |
      | dependency_provider |
      | region              |

  Scenario: Avoid duplicate provider collection
    Given multiple workloads depend on one resource
    When metrics are collected
    Then provider metrics must be collected once
    And workload-specific series must be derived from graph relationships

  Scenario: Expose stale data age
    Given a metric sample is older than expected
    When metrics are exported
    Then sample age must be exposed
