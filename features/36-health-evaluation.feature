@phase-7
Feature: Dependency health evaluation
  As a service owner
  I want a normalized health state
  So that dependencies can be compared and prioritized

  Scenario: Mark a healthy dependency
    Given all available signals are within healthy thresholds
    When health evaluation runs
    Then status must be "healthy"

  Scenario: Mark a degraded dependency
    Given one or more warning thresholds are exceeded
    And no hard failure exists
    When health evaluation runs
    Then status must be "degraded"

  Scenario: Mark a critical dependency
    Given requests are rejected due to capacity or availability failure
    When health evaluation runs
    Then status must be "critical"

  Scenario: Mark an unknown dependency
    Given telemetry is missing or stale
    When health evaluation runs
    Then status must be "unknown"
    And the dependency must not be reported as healthy

  Scenario: Include contributing reasons
    Given a dependency is degraded
    When health is returned
    Then contributing signals must be included
    And evaluated thresholds must be included

  Scenario: Support resource-specific profiles
    Given a resource type has a dedicated health profile
    When evaluation runs
    Then the dedicated profile must be used
