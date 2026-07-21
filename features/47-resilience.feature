@phase-0 @phase-7
Feature: Service resilience
  As a platform operator
  I want failures isolated
  So that one provider failure does not stop the service

  @phase-0
  Scenario: Restart without data loss
    Given dependency state is persisted
    When the service restarts
    Then known entities and relationships must be restored

  @phase-7
  Scenario: Kubernetes API unavailable
    Given the Kubernetes API is unavailable
    When discovery runs
    Then existing workload data must remain available
    And provider collection for known dependencies may continue

  @phase-7
  Scenario: Azure Resource Graph unavailable
    Given Azure Resource Graph is unavailable
    When inventory runs
    Then the last successful inventory must remain active
    And runtime processing must continue

  @phase-7
  Scenario: Metrics provider unavailable
    Given Azure Monitor or a provider API is unavailable
    When collection runs
    Then other providers must continue
    And stale data age must increase

  @phase-7
  Scenario: Event bus unavailable
    Given the event bus is unavailable
    When events are published
    Then events must be buffered within bounded limits
    And publication must be retried

  @phase-7
  Scenario: Metrics backend unavailable
    Given the metrics backend is unavailable
    When export runs
    Then bounded buffering must be used
    And dropped samples must be counted
