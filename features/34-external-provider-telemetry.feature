@phase-8
Feature: External provider telemetry
  As a service owner
  I want telemetry for third-party dependencies
  So that provider failures and limits are visible

  Scenario: Collect passive RED signals
    Given no provider API credentials are configured
    And OpenTelemetry or runtime telemetry is available
    When telemetry is processed
    Then request rate may be generated
    And error rate may be generated
    And request duration may be generated

  Scenario: Extract rate-limit headers
    Given a provider response contains rate-limit headers
    When response metadata is processed
    Then the limit must be extracted
    And the remaining value must be extracted
    And the reset timestamp must be extracted when present

  Scenario: Collect provider usage through an adapter
    Given a provider adapter has read-only access
    When provider collection runs
    Then account usage must be collected
    And contractual limits must be collected
    And provider health may be collected

  Scenario: Handle unavailable provider API
    Given a provider usage API is unavailable
    When provider collection runs
    Then passive telemetry must continue
    And the provider API failure must not stop other providers
