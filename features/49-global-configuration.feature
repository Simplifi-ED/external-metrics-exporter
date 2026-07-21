@phase-0
Feature: Global configuration
  As a platform operator
  I want global configuration
  So that resources do not require individual configuration

  Scenario: Configure discovery intervals
    Given global discovery intervals are configured
    When the service starts
    Then Kubernetes, cloud and metric discovery must use their respective intervals

  Scenario: Configure confidence thresholds
    Given confidence thresholds are configured
    When dependency classification runs
    Then the configured thresholds must be applied

  Scenario: Configure supported resource types
    Given a resource-type allowlist is configured
    When inventory runs
    Then supported types must be processed

  Scenario: Configure cardinality budgets
    Given global and per-resource series budgets are configured
    When series are generated
    Then the budgets must be enforced

  Scenario: Configure evidence expiration
    Given evidence retention windows are configured
    When reconciliation runs
    Then stale evidence must expire according to policy

  Scenario: Onboard a new resource automatically
    Given a new supported resource is used by a workload
    When discovery runs
    Then the dependency must be discovered
    And no resource-specific configuration must be required
