@phase-5
Feature: Azure metric definition discovery
  As a platform observer
  I want to discover metrics dynamically
  So that resource-specific metric configuration is unnecessary

  Scenario: Discover metrics for an active resource
    Given an active Azure resource exposes Azure Monitor metrics
    When metric definition discovery runs
    Then supported metric names must be recorded
    And supported aggregations must be recorded
    And supported dimensions must be recorded
    And units must be recorded

  Scenario: Cache metric definitions
    Given metric definitions were previously retrieved
    And the cache has not expired
    When collection runs
    Then cached definitions must be reused

  Scenario: Refresh expired definitions
    Given the definition cache has expired
    When metric discovery runs
    Then definitions must be refreshed

  Scenario: Handle unsupported resources
    Given a resource exposes no Azure Monitor metrics
    When metric discovery runs
    Then the resource must remain in the graph
    And its telemetry status must be "unsupported"

  Scenario: Handle partial metric definition failure
    Given one metric definition request fails
    When discovery runs
    Then other resources must continue to be processed
