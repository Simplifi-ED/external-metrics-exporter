@phase-5
Feature: Quota discovery
  As a platform operator
  I want to discover effective quotas
  So that exhaustion can be detected before rejection

  Scenario: Retrieve a provider quota
    Given a provider exposes a quota API
    When quota collection runs
    Then current usage must be retrieved
    And effective quota must be retrieved
    And reset information must be recorded when available

  Scenario: Calculate quota utilization
    Given current usage is 8000
    And the effective quota is 10000
    When quota evaluation runs
    Then utilization must equal 0.80
    And remaining quota must equal 0.20

  Scenario: Handle an unknown quota
    Given no provider quota can be retrieved
    When quota evaluation runs
    Then quota status must be "unknown"
    And no remaining ratio must be fabricated

  Scenario: Handle quota reset
    Given a quota resets periodically
    And the reset timestamp is known
    When quota evaluation runs
    Then the reset timestamp must be exposed

  Scenario: Detect provider rejection
    Given the provider rejects requests due to quota exhaustion
    When telemetry is processed
    Then the dependency must be marked critical
    And the reason must be "hard-quota-exceeded"
