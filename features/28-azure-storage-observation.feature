@phase-6
Feature: Azure Storage observation
  As a service owner
  I want Azure Storage resources monitored
  So that storage dependencies can be included in workload health

  Scenario: Monitor transaction traffic
    Given transaction count metrics are available
    When normalization runs
    Then transaction rate must be exposed as traffic

  Scenario: Monitor availability
    Given availability metrics are available
    When normalization runs
    Then availability must be exposed as a health signal

  Scenario: Monitor errors
    Given response categories include failed operations
    When normalization runs
    Then failed operations must contribute to error rate

  Scenario: Monitor latency
    Given server latency and end-to-end latency are available
    When normalization runs
    Then both raw metrics may be retained
    And one must be selected as the Golden Signal latency

  Scenario: Monitor capacity
    Given throughput, IOPS or storage limits are known
    When capacity evaluation runs
    Then corresponding saturation ratios must be calculated
