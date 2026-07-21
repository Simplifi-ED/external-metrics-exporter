@phase-4
Feature: Active dependency classification
  As a platform observer
  I want to distinguish actual dependencies from possible dependencies
  So that monitoring remains accurate

  Scenario: Confirm with runtime evidence
    Given a workload has network-observed evidence for a resource
    When confidence evaluation runs
    Then the dependency must be classified as active

  Scenario: Confirm with multiple independent evidence sources
    Given a dependency is declared
    And authorized
    And DNS-observed
    When confidence evaluation runs
    Then the combined confidence must exceed the active threshold

  Scenario: Keep RBAC-only dependency as candidate
    Given a workload identity can access a resource
    But no runtime or configuration evidence exists
    When confidence evaluation runs
    Then the dependency must remain a candidate

  Scenario: Reject a false-positive relationship
    Given an operator rejects a discovered relationship
    When reconciliation runs
    Then the relationship must remain rejected
    And it must not appear in active dependency views

  Scenario: Reactivate a dependency with new evidence
    Given a dependency was inactive
    And new runtime evidence appears
    When confidence evaluation runs
    Then the dependency may become active again
