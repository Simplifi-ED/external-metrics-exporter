@phase-7
Feature: Dependency event publication
  As a downstream graph or incident system
  I want dependency lifecycle events
  So that state changes can be processed asynchronously

  Scenario: Publish dependency discovery
    Given a new active dependency is discovered
    When reconciliation completes
    Then a dependency discovered event must be published

  Scenario: Publish dependency confirmation
    Given a candidate dependency becomes confirmed
    When confidence evaluation runs
    Then a dependency confirmed event must be published

  Scenario: Publish dependency deactivation
    Given an active dependency becomes inactive
    When reconciliation runs
    Then a dependency inactive event must be published

  Scenario: Publish health change
    Given a dependency changes from healthy to degraded
    When health evaluation runs
    Then a health changed event must be published

  Scenario: Avoid duplicate events
    Given dependency state has not changed
    When another evaluation runs
    Then no duplicate state-change event must be published

  Scenario: Retry event publication
    Given the event bus is temporarily unavailable
    When publication fails
    Then the event must be retained for retry
