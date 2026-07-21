@phase-6
Feature: RED signal normalization
  As a service owner
  I want external dependency telemetry normalized into RED signals
  So that different resource types can be compared

  Scenario: Normalize request rate
    Given a resource exposes operation count metrics
    When RED normalization runs
    Then an external dependency request rate must be produced

  Scenario: Normalize errors
    Given a resource exposes failed operation metrics
    When RED normalization runs
    Then an external dependency error rate must be produced

  Scenario: Normalize latency
    Given a resource exposes latency metrics
    When RED normalization runs
    Then an external dependency duration metric must be produced
    And its unit must be seconds

  Scenario: Select the preferred latency source
    Given multiple latency metrics exist
    When normalization runs
    Then the selected Golden Signal latency source must follow the resource profile

  Scenario: Mark unsupported latency
    Given a resource exposes no meaningful latency metric
    When normalization runs
    Then latency must be marked unsupported
    And no zero-valued latency metric must be created
