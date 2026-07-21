@phase-6
Feature: Azure Load Balancer observation
  As a platform operator
  I want Load Balancer health and capacity monitored
  So that cluster network degradation is visible

  Scenario: Discover backend pools
    Given a Load Balancer is associated with a cluster
    When topology discovery runs
    Then backend pools must be recorded

  Scenario: Discover health probes
    Given a Load Balancer has health probes
    When topology discovery runs
    Then health probe configuration must be recorded

  Scenario: Detect unhealthy backends
    Given health probe metrics report unhealthy backends
    When health evaluation runs
    Then the Load Balancer must be marked degraded

  Scenario: Detect SNAT exhaustion risk
    Given SNAT capacity information is available
    And remaining SNAT capacity is below threshold
    When capacity evaluation runs
    Then a saturation warning must be generated
    And the reason must be "snat-capacity"

  Scenario: Avoid fabricated latency
    Given no request latency metric exists
    When Golden Signals are generated
    Then latency must be marked unsupported
