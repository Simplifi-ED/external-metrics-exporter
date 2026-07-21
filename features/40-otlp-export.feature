@phase-8
Feature: OTLP metric export
  As an OpenTelemetry backend
  I want normalized dependency signals exported through OTLP
  So that the service is not tied to Prometheus

  Scenario: Export normalized metrics through OTLP
    Given OTLP export is enabled
    When signals are generated
    Then signals must be sent through OTLP metrics

  Scenario: Preserve resource attributes
    Given a signal belongs to an external dependency
    When exported through OTLP
    Then tenant, cluster, workload and dependency attributes must be preserved

  Scenario: Handle OTLP backend failure
    Given the OTLP backend is unavailable
    When export runs
    Then bounded retries must be applied
    And the service must not consume unbounded memory
