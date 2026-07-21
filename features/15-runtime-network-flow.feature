@phase-2
Feature: Runtime network flow observation
  As a platform observer
  I want to observe outbound network connections
  So that actively used dependencies can be detected

  Background:
    Given network events are received from an eBPF or runtime telemetry source

  Scenario: Associate an outbound connection with a workload
    Given a Pod connects to destination IP "10.0.20.15"
    When the event is processed
    Then the source Pod must be resolved
    And its owner workload must be resolved
    And a network-observed dependency must be created

  Scenario: Aggregate pod connections at workload level
    Given multiple replicas of the same workload connect to the same endpoint
    When connection aggregation runs
    Then one workload-to-endpoint relationship must be maintained
    And pod-level evidence must remain available

  Scenario: Record destination port
    Given a workload connects to port 443
    When the network event is processed
    Then the endpoint protocol and port must be recorded

  Scenario: Record first-seen and last-seen timestamps
    Given a dependency is observed repeatedly
    When new events are processed
    Then the first-seen timestamp must remain unchanged
    And the last-seen timestamp must be updated

  Scenario: Expire inactive runtime relationships
    Given a network dependency has not been observed during the expiration window
    When reconciliation runs
    Then the relationship must be marked inactive
    And historical evidence must be preserved

  Scenario: Handle unsupported network events
    Given a network event cannot be mapped to a Pod
    When the event is processed
    Then the event must be counted as unresolved
    And the collection pipeline must continue
