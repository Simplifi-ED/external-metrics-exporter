@phase-5
Feature: Azure metric collection
  As a platform observer
  I want to collect metrics for active dependencies
  So that their health can be evaluated

  Scenario: Collect metrics for an active dependency
    Given a resource is an active dependency
    And metric definitions are available
    When collection runs
    Then supported metrics must be queried
    And the collection timestamp must be recorded

  Scenario: Skip candidate-only resources
    Given a resource is only an authorization candidate
    When collection runs
    Then its metrics must not be collected by default

  Scenario: Batch compatible resources
    Given multiple active resources belong to the same region and subscription
    When collection runs
    Then compatible resources must be grouped into batch requests

  Scenario: Respect batch size
    Given more resources exist than the configured batch size
    When requests are built
    Then no batch may exceed the configured limit

  Scenario: Handle provider throttling
    Given Azure returns a throttling response
    When the response is processed
    Then exponential backoff must be applied
    And the throttling must be exposed as an internal metric
    And the entire cycle must not fail

  Scenario: Handle partial batch failure
    Given a batch contains multiple resources
    And some resources fail
    When the batch response is processed
    Then successful results must be retained
    And failed resources must be retried independently

  Scenario: Preserve last known data
    Given current collection fails
    And previous valid samples exist
    When health evaluation runs
    Then the last known samples may remain available
    And their age must be exposed
