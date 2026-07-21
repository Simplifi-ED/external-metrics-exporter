@phase-7
Feature: Observer service-level objectives
  Scenario: Runtime dependency freshness
    Given a new runtime dependency appears
    When the observer operates normally
    Then the dependency should be visible within five minutes

  Scenario: Cloud inventory freshness
    Given a cloud resource changes
    When the observer operates normally
    Then the change should be visible within fifteen minutes

  Scenario: Metric freshness
    Given the provider exposes a new metric sample
    When the observer operates normally
    Then the normalized signal should be available within five minutes

  Scenario: Health event delivery
    Given a critical dependency health change occurs
    When the observer operates normally
    Then the health event should be published within one minute

  Scenario: Query API availability
    Given the service is in production
    Then API availability must meet the configured SLO
