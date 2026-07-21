@phase-6
Feature: Cache resource observation
  As a service owner
  I want cache dependencies monitored
  So that memory and connection saturation are visible

  Scenario: Monitor memory utilization
    Given used memory and effective memory limit are available
    When USE normalization runs
    Then memory utilization must be calculated

  Scenario: Monitor connection utilization
    Given connected client count and maximum connection count are known
    When USE normalization runs
    Then connection utilization must be calculated

  Scenario: Monitor evictions
    Given eviction metrics are available
    When health evaluation runs
    Then evictions must contribute to degradation

  Scenario: Monitor operation rate
    Given operation count metrics are available
    When RED normalization runs
    Then request rate must be produced

  Scenario: Monitor latency where supported
    Given operation latency metrics exist
    When RED normalization runs
    Then request duration must be produced
