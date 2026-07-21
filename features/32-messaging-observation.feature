@phase-6
Feature: Messaging service observation
  As a service owner
  I want messaging dependencies monitored
  So that throughput, backlog and failures are visible

  Scenario: Monitor incoming message rate
    Given incoming message metrics are available
    When RED normalization runs
    Then incoming message rate must be exposed

  Scenario: Monitor outgoing message rate
    Given outgoing message metrics are available
    When RED normalization runs
    Then outgoing message rate must be exposed

  Scenario: Monitor dead-letter messages
    Given dead-letter metrics are available
    When health evaluation runs
    Then dead-letter growth must contribute to degradation

  Scenario: Monitor active backlog
    Given active message count is available
    And capacity or business thresholds are configured
    When USE normalization runs
    Then queue saturation must be calculated

  Scenario: Monitor provider throttling
    Given the messaging provider throttles operations
    When telemetry is processed
    Then saturation must be marked present
